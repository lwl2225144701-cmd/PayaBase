import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Loader2, Search, X } from "lucide-react";
import { api } from "@/lib/api";
import { formatShortTime } from "@/lib/feishu";
import { useI18n } from "@/lib/i18n";
import type { FeishuImportItemPayload, FeishuNode, FeishuSpace } from "@/types";
import { FeishuLogo } from "./FeishuLogo";
import { useToast } from "./Toast";

interface FeishuImportModalProps {
  open: boolean;
  kbId: string;
  kbName: string;
  onClose: () => void;
  onImported: () => Promise<void> | void;
}

function renderHighlightedTitle(title: string, query: string) {
  const q = query.trim();
  if (!q) return title;
  const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const parts = title.split(new RegExp(`(${escaped})`, "gi"));
  return parts.map((part, idx) =>
    part.toLowerCase() === q.toLowerCase() ? (
      <span key={idx} className="search-hl">
        {part}
      </span>
    ) : (
      <span key={idx}>{part}</span>
    )
  );
}

export function FeishuImportModal({
  open,
  kbId,
  kbName,
  onClose,
  onImported,
}: FeishuImportModalProps) {
  const { locale } = useI18n();
  const { toast } = useToast();

  const [spaces, setSpaces] = useState<FeishuSpace[]>([]);
  const [spacesLoading, setSpacesLoading] = useState(false);
  const [spacesError, setSpacesError] = useState("");
  const [activeSpaceId, setActiveSpaceId] = useState("");

  const [nodes, setNodes] = useState<FeishuNode[]>([]);
  const [nodesLoading, setNodesLoading] = useState(false);
  const [nodesError, setNodesError] = useState("");
  const [spaceNodeCounts, setSpaceNodeCounts] = useState<Record<string, number>>({});

  // Top-right instant cross-space search
  const [query, setQuery] = useState("");
  const [searchResults, setSearchResults] = useState<FeishuNode[]>([]);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState("");

  // Selected items persisted across space switches & searches (keyed by source_uri)
  const [selectedMap, setSelectedMap] = useState<Record<string, FeishuNode>>({});

  // Import progress state
  const [importing, setImporting] = useState(false);
  const [progressPct, setProgressPct] = useState(0);
  const [progressText, setProgressText] = useState("");

  const activeSpace = useMemo(
    () => spaces.find((s) => s.space_id === activeSpaceId) ?? null,
    [spaces, activeSpaceId]
  );

  const loadNodesForSpace = useCallback(
    async (space: FeishuSpace) => {
      if (!kbId) return;
      setNodesLoading(true);
      setNodesError("");
      try {
        const list = await api.listFeishuSpaceNodes(space.space_id, {
          kbId,
          spaceName: space.name,
        });
        setNodes(list);
        setSpaceNodeCounts((prev) => ({ ...prev, [space.space_id]: list.length }));
      } catch (err) {
        setNodes([]);
        setNodesError(
          err instanceof Error
            ? err.message
            : locale === "zh"
              ? "加载知识空间文档失败"
              : "Failed to load space documents"
        );
      } finally {
        setNodesLoading(false);
      }
    },
    [kbId, locale]
  );

  // Load spaces whenever modal opens
  useEffect(() => {
    if (!open) return;
    setQuery("");
    setSearchResults([]);
    setSearchError("");
    setSelectedMap({});
    setImporting(false);
    setProgressPct(0);

    let cancelled = false;
    setSpacesLoading(true);
    setSpacesError("");
    void api
      .listFeishuSpaces()
      .then((list) => {
        if (cancelled) return;
        setSpaces(list);
        if (list.length > 0) {
          setActiveSpaceId((prev) =>
            prev && list.some((s) => s.space_id === prev) ? prev : list[0].space_id
          );
        } else {
          setActiveSpaceId("");
          setNodes([]);
        }
      })
      .catch((err) => {
        if (cancelled) return;
        setSpaces([]);
        setSpacesError(
          err instanceof Error
            ? err.message
            : locale === "zh"
              ? "获取飞书知识库失败"
              : "Failed to load Feishu spaces"
        );
      })
      .finally(() => {
        if (!cancelled) setSpacesLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [open, locale]);

  // Load active space nodes when space changes
  useEffect(() => {
    if (!open || !activeSpace) return;
    void loadNodesForSpace(activeSpace);
  }, [open, activeSpace, loadNodesForSpace]);

  // Debounced cross-space search
  const searchReqIdRef = useRef(0);
  useEffect(() => {
    if (!open) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setSearchResults([]);
      setSearchError("");
      setSearching(false);
      return;
    }

    const reqId = ++searchReqIdRef.current;
    setSearching(true);
    setSearchError("");
    const timer = window.setTimeout(() => {
      void api
        .searchFeishuDocs(trimmed, kbId)
        .then((res) => {
          if (searchReqIdRef.current !== reqId) return;
          setSearchResults(res);
        })
        .catch((err) => {
          if (searchReqIdRef.current !== reqId) return;
          setSearchResults([]);
          setSearchError(
            err instanceof Error
              ? err.message
              : locale === "zh"
                ? "搜索飞书文档失败"
                : "Failed to search Feishu docs"
          );
        })
        .finally(() => {
          if (searchReqIdRef.current === reqId) {
            setSearching(false);
          }
        });
    }, 300);

    return () => window.clearTimeout(timer);
  }, [open, query, kbId, locale]);

  // Escape closes modal when not actively importing
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !importing) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, importing, onClose]);

  const toggleSelect = (item: FeishuNode) => {
    const key = item.source_uri || item.node_token;
    setSelectedMap((prev) => {
      const next = { ...prev };
      if (next[key]) {
        delete next[key];
      } else {
        next[key] = item;
      }
      return next;
    });
  };

  const selectedItems = useMemo(() => Object.values(selectedMap), [selectedMap]);

  const handleConfirmImport = async () => {
    if (!kbId || selectedItems.length === 0 || importing) return;
    setImporting(true);
    setProgressPct(25);
    setProgressText(locale === "zh" ? "拉取正文..." : "Fetching content...");

    const tick = window.setInterval(() => {
      setProgressPct((prev) => {
        if (prev >= 88) return prev;
        if (prev >= 55) {
          setProgressText(locale === "zh" ? "写入索引..." : "Indexing...");
        }
        return Math.min(88, prev + 9);
      });
    }, 450);

    try {
      const payload: FeishuImportItemPayload[] = selectedItems.map((item) => ({
        node_token: item.node_token,
        obj_token: item.obj_token,
        obj_type: item.obj_type,
        title: item.title,
        space_id: item.space_id || activeSpace?.space_id,
        space_name: item.space_name || activeSpace?.name,
        web_url: item.web_url,
        source_uri: item.source_uri,
      }));
      const res = await api.importFeishuDocs(kbId, payload);
      window.clearInterval(tick);
      setProgressPct(100);

      const okCount = res.imported + res.updated;
      if (okCount > 0) {
        const msg =
          locale === "zh"
            ? res.updated > 0 && res.imported > 0
              ? `已导入 ${res.imported} 篇、更新 ${res.updated} 篇飞书文档`
              : res.updated > 0
                ? `已更新 ${res.updated} 篇飞书文档`
                : `已导入 ${res.imported} 篇飞书文档`
            : `Imported ${okCount} Feishu doc${okCount > 1 ? "s" : ""}`;
        toast(msg, "success");
      }
      if (res.failed > 0) {
        const firstErr = res.items.find((x) => x.status === "failed");
        toast(
          firstErr?.error
            ? `${firstErr.title || "导入失败"}：${firstErr.error}`
            : locale === "zh"
              ? `${res.failed} 篇文档导入失败`
              : `${res.failed} doc(s) failed to import`,
          "error"
        );
      }

      if (okCount > 0) {
        setSelectedMap({});
        await onImported();
      }
    } catch (err) {
      window.clearInterval(tick);
      toast(
        err instanceof Error
          ? err.message
          : locale === "zh"
            ? "导入飞书文档失败"
            : "Failed to import Feishu docs",
        "error"
      );
    } finally {
      window.clearInterval(tick);
      setImporting(false);
      setProgressPct(0);
    }
  };

  if (!open) return null;

  const isSearchMode = query.trim().length > 0;
  const visibleItems = isSearchMode ? searchResults : nodes;
  const listLoading = isSearchMode ? searching : nodesLoading;
  const listError = isSearchMode ? searchError : nodesError;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/35 p-4 backdrop-blur-[2px]"
      onClick={() => !importing && onClose()}
    >
      <div
        className="animate-pop-in flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-line bg-surface shadow-2xl dark:bg-[#1C1C20]"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-label={locale === "zh" ? "从飞书导入" : "Import from Feishu"}
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-3 border-b border-line px-5 py-3.5">
          <div className="flex min-w-0 items-center gap-2">
            <FeishuLogo className="h-5 w-5 shrink-0" />
            <h2 className="shrink-0 text-[15px] font-semibold text-ink">
              {locale === "zh" ? "从飞书导入" : "Import from Feishu"}
            </h2>
            <span className="hidden text-xs text-ink-muted sm:inline">→</span>
            <span className="hidden truncate text-xs text-ink-secondary sm:inline">{kbName}</span>
          </div>

          <div className="flex items-center gap-2">
            <div className="relative w-44 sm:w-52">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={locale === "zh" ? "搜索飞书文档..." : "Search Feishu docs..."}
                className="w-full rounded-lg border border-line bg-subtle/40 py-1.5 pl-8 pr-7 text-xs text-ink outline-none transition placeholder:text-ink-muted focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery("")}
                  aria-label={locale === "zh" ? "清除搜索" : "Clear search"}
                  className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-ink-muted hover:text-ink"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </div>

            <button
              type="button"
              disabled={importing}
              onClick={onClose}
              aria-label={locale === "zh" ? "关闭" : "Close"}
              className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink disabled:opacity-40"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Single-View Body: Left My Feishu Spaces + Right Checkbox List */}
        <div className="flex min-h-[340px] flex-1 flex-col overflow-hidden sm:flex-row">
          <aside className="scrollbar-thin max-h-40 w-full shrink-0 overflow-y-auto border-b border-line bg-subtle/30 p-2.5 sm:max-h-none sm:w-48 sm:border-b-0 sm:border-r dark:bg-[#141416]">
            <div className="mb-1.5 px-2.5 text-[11px] font-medium text-ink-muted">
              {locale === "zh" ? "我的飞书知识库" : "My Feishu Spaces"}
            </div>
            {spacesLoading ? (
              <div className="space-y-1.5 px-1 py-2">
                <div className="h-7 animate-pulse rounded-lg bg-subtle" />
                <div className="h-7 animate-pulse rounded-lg bg-subtle/80" />
                <div className="h-7 animate-pulse rounded-lg bg-subtle/60" />
              </div>
            ) : spacesError ? (
              <div className="px-2 py-3 text-[11px] text-conflict">{spacesError}</div>
            ) : spaces.length === 0 ? (
              <div className="px-2 py-3 text-[11px] text-ink-muted">
                {locale === "zh" ? "暂无可访问的知识库" : "No accessible spaces"}
              </div>
            ) : (
              <div className="space-y-1">
                {spaces.map((sp) => {
                  const active = !isSearchMode && sp.space_id === activeSpaceId;
                  const count = spaceNodeCounts[sp.space_id];
                  return (
                    <button
                      key={sp.space_id}
                      type="button"
                      onClick={() => {
                        setActiveSpaceId(sp.space_id);
                        if (query) setQuery("");
                      }}
                      className={[
                        "flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition",
                        active
                          ? "bg-accent-soft font-semibold text-accent"
                          : "text-ink-secondary hover:bg-subtle hover:text-ink",
                      ].join(" ")}
                      title={sp.name}
                    >
                      <span className="truncate">{sp.name}</span>
                      {count !== undefined && (
                        <span className="shrink-0 font-mono text-[10.5px] opacity-70">{count}</span>
                      )}
                    </button>
                  );
                })}
              </div>
            )}
          </aside>

          <div className="scrollbar-thin flex-1 overflow-y-auto p-3.5">
            {isSearchMode && (
              <div className="mb-2 flex items-center justify-between px-1 text-[11px] text-ink-muted">
                <span>
                  {locale === "zh"
                    ? `全飞书搜索「${query.trim()}」· ${searchResults.length} 条`
                    : `Search "${query.trim()}" · ${searchResults.length} results`}
                </span>
                <button
                  type="button"
                  onClick={() => setQuery("")}
                  className="text-accent hover:underline"
                >
                  {locale === "zh" ? "清除" : "Clear"}
                </button>
              </div>
            )}

            {listLoading ? (
              <div className="flex flex-col items-center justify-center gap-2 py-16 text-xs text-ink-muted">
                <Loader2 className="h-4 w-4 animate-spin text-accent" />
                <span>
                  {isSearchMode
                    ? locale === "zh"
                      ? "正在跨空间搜索..."
                      : "Searching Feishu..."
                    : locale === "zh"
                      ? "正在加载文档列表..."
                      : "Loading documents..."}
                </span>
              </div>
            ) : listError ? (
              <div className="rounded-xl border border-conflict-border bg-conflict-soft px-3.5 py-3 text-xs text-conflict">
                {listError}
              </div>
            ) : visibleItems.length === 0 ? (
              <div className="py-14 text-center text-xs text-ink-muted">
                {isSearchMode
                  ? locale === "zh"
                    ? "未找到匹配文档"
                    : "No matching documents"
                  : locale === "zh"
                    ? "当前知识库暂无文档"
                    : "No documents in this space"}
              </div>
            ) : (
              <div className="space-y-1.5">
                {visibleItems.map((item) => {
                  const key = item.source_uri || item.node_token;
                  const checked = Boolean(selectedMap[key]);
                  const timeStr = formatShortTime(item.updated_at, locale);
                  const subParts = isSearchMode
                    ? [item.space_name, timeStr].filter(Boolean)
                    : [timeStr, item.obj_type && item.obj_type !== "DOCX" ? item.obj_type : ""].filter(
                        Boolean
                      );

                  return (
                    <label
                      key={key}
                      className={[
                        "flex cursor-pointer items-center justify-between gap-3 rounded-xl border px-3 py-2.5 transition",
                        checked
                          ? "border-accent-border bg-accent-soft/25"
                          : "border-line/70 bg-surface hover:bg-subtle/40 dark:bg-[#141416]",
                      ].join(" ")}
                    >
                      <div className="flex min-w-0 items-center gap-2.5">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleSelect(item)}
                          className="h-4 w-4 shrink-0 rounded accent-[#1E3A8A]"
                        />
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="feishu-badge shrink-0 rounded border px-1 py-0.2 font-mono text-[9.5px] font-semibold uppercase">
                              {item.obj_type || "WIKI"}
                            </span>
                            <span className="truncate text-xs font-medium text-ink">
                              {renderHighlightedTitle(item.title, query)}
                            </span>
                          </div>
                          {subParts.length > 0 && (
                            <div className="mt-0.5 truncate text-[11px] text-ink-muted">
                              {subParts.join(" · ")}
                            </div>
                          )}
                        </div>
                      </div>

                      <div className="shrink-0">
                        {item.imported ? (
                          item.has_update ? (
                            <span className="rounded-full bg-warn-soft px-2 py-0.5 text-[10px] font-medium text-warn">
                              {locale === "zh" ? "有更新" : "Update"}
                            </span>
                          ) : (
                            <span className="rounded-full bg-aligned-soft px-2 py-0.5 text-[10px] font-medium text-aligned">
                              {locale === "zh" ? "已同步" : "Synced"}
                            </span>
                          )
                        ) : (
                          <span className="rounded-full bg-subtle px-2 py-0.5 text-[10px] text-ink-muted dark:bg-[#252529]">
                            {locale === "zh" ? "未导入" : "New"}
                          </span>
                        )}
                      </div>
                    </label>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        {/* Import Progress Bar */}
        {importing && (
          <div className="border-t border-accent-border bg-accent-soft/50 px-5 py-2.5">
            <div className="flex items-center justify-between text-xs font-medium text-accent">
              <span className="inline-flex items-center gap-2">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                <span>{progressText || (locale === "zh" ? "正在导入..." : "Importing...")}</span>
              </span>
              <span className="font-mono">{progressPct}%</span>
            </div>
            <div className="mt-1.5 h-[3px] w-full overflow-hidden rounded-full bg-accent/15">
              <div
                className="h-full rounded-full bg-accent transition-all duration-300"
                style={{ width: `${progressPct}%` }}
              />
            </div>
          </div>
        )}

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-line px-5 py-3">
          <div className="text-xs text-ink-secondary">
            {locale === "zh" ? (
              <>
                已选 <strong className="text-ink">{selectedItems.length}</strong> 篇
              </>
            ) : (
              <>
                Selected <strong className="text-ink">{selectedItems.length}</strong>
              </>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={importing}
              onClick={onClose}
              className="rounded-xl border border-line px-3.5 py-1.5 text-xs font-medium text-ink-secondary transition hover:bg-subtle disabled:opacity-40"
            >
              {locale === "zh" ? "取消" : "Cancel"}
            </button>
            <button
              type="button"
              disabled={selectedItems.length === 0 || importing}
              onClick={() => void handleConfirmImport()}
              className="sapphire-enamel rounded-xl px-4 py-1.5 text-xs font-semibold disabled:opacity-45"
            >
              {importing
                ? locale === "zh"
                  ? "导入中..."
                  : "Importing..."
                : locale === "zh"
                  ? "导入"
                  : "Import"}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
