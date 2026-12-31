import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertCircle,
  Check,
  Eye,
  FileText,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  Sparkles,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import { api } from "@/lib/api";
import { connectorStatusDotClass, formatShortTime, parseFeishuSourceMeta } from "@/lib/feishu";
import { useI18n } from "@/lib/i18n";
import { formatParseProgress } from "@/lib/parseProgress";
import { leafHeading, stripMarkdownSyntax } from "@/lib/snippet";
import type { ConnectorState, DocumentItem, SearchHit } from "@/types";
import { FeishuLogo } from "./FeishuLogo";
import { useToast } from "./Toast";

interface SourcesDrawerProps {
  open: boolean;
  kbId: string;
  kbName: string;
  docs: DocumentItem[];
  scopedDocIds: string[]; // empty = all docs in scope
  uploading: boolean;
  feishuState?: ConnectorState;
  onClose: () => void;
  onChangeScope: (nextIds: string[]) => void;
  onUploadFiles: (files: FileList | File[]) => Promise<void>;
  onOpenFeishuImport?: () => void;
  onSyncDoc?: (doc: DocumentItem) => Promise<void>;
  onDeleteDoc: (doc: DocumentItem) => Promise<void>;
  onRetryDoc?: (doc: DocumentItem) => Promise<void>;
  onPreviewSection: (docId: string, docTitle: string, sectionNo?: number) => void;
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function fileBadgeStyle(ext: string): string {
  switch (ext.toLowerCase()) {
    case "pdf":
      return "bg-conflict-soft text-conflict border-conflict-border";
    case "docx":
      return "bg-accent-soft text-accent border-accent-border";
    case "md":
      return "bg-aligned-soft text-aligned border-aligned-border";
    default:
      return "bg-subtle text-ink-secondary border-line";
  }
}

export function SourcesDrawer({
  open,
  kbId,
  kbName,
  docs,
  scopedDocIds,
  uploading,
  feishuState,
  onClose,
  onChangeScope,
  onUploadFiles,
  onOpenFeishuImport,
  onSyncDoc,
  onDeleteDoc,
  onRetryDoc,
  onPreviewSection,
}: SourcesDrawerProps) {
  const { toast } = useToast();
  const { locale, t } = useI18n();
  const [filterMode, setFilterMode] = useState<"files" | "fts">("files");
  const [query, setQuery] = useState("");
  const [onlySelected, setOnlySelected] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [deletingId, setDeletingId] = useState("");
  const [retryingId, setRetryingId] = useState("");
  const [syncingId, setSyncingId] = useState("");

  // Instant SQLite FTS5 content search inside drawer
  const [ftsSearching, setFtsSearching] = useState(false);
  const [ftsHits, setFtsHits] = useState<SearchHit[]>([]);
  const [ftsLatency, setFtsLatency] = useState<number | null>(null);

  const fileInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  const isAllInScope = scopedDocIds.length === 0;
  const scopedSet = useMemo(() => new Set(scopedDocIds), [scopedDocIds]);

  const isDocChecked = (id: string) => isAllInScope || scopedSet.has(id);

  const toggleDoc = (id: string) => {
    if (isAllInScope) {
      // Unchecking one doc from "all" selects all other docs.
      const rest = docs.map((d) => d.id).filter((x) => x !== id);
      onChangeScope(rest);
      return;
    }
    if (scopedSet.has(id)) {
      const next = scopedDocIds.filter((x) => x !== id);
      // If user unchecks the last doc, don't silently revert to all; keep empty only if explicit or guard
      if (next.length === 0) {
        toast(t.scopeMinOneDoc, "info");
        return;
      }
      onChangeScope(next);
    } else {
      const next = [...scopedDocIds, id];
      if (next.length >= docs.length) {
        onChangeScope([]); // All docs selected -> canonical "all"
      } else {
        onChangeScope(next);
      }
    }
  };

  const filteredDocs = useMemo(() => {
    const q = query.trim().toLowerCase();
    return docs.filter((d) => {
      if (onlySelected && !isDocChecked(d.id)) return false;
      if (q && !d.title.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [docs, query, onlySelected, isAllInScope, scopedSet]);

  const handleFTSSearch = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = query.trim();
    if (!q || !kbId) return;
    setFtsSearching(true);
    try {
      const res = await api.searchKB(kbId, q, 15);
      setFtsHits(res.hits);
      setFtsLatency(res.latency_ms);
    } catch (err) {
      toast(err instanceof Error ? err.message : t.ftsSearchFailed, "error");
    } finally {
      setFtsSearching(false);
    }
  };

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setDragging(false);
    if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
      void onUploadFiles(e.dataTransfer.files);
    }
  };

  if (!open) return null;

  const inScopeCount = isAllInScope ? docs.length : scopedDocIds.length;

  return (
    <div
      className="fixed inset-0 z-50 flex justify-start bg-black/25 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <aside
        className="flex h-full w-full max-w-md flex-col border-r border-line bg-surface shadow-float"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b border-line px-5 py-4">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h2 className="text-[15px] font-bold text-ink">{t.sourcesDrawerTitle}</h2>
              <span className="rounded-full bg-accent-soft px-2 py-0.5 text-[11px] font-semibold text-accent">
                {t.inScopeBadge(inScopeCount, docs.length)}
              </span>
            </div>
            <p className="mt-0.5 truncate text-xs text-ink-muted">
              {t.sourcesDrawerSub(kbName)}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink"
            aria-label={t.closeSourcesDrawer}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Side-by-Side Local Upload / Feishu Import Actions */}
        <div
          className="border-b border-line px-5 py-3"
          onDragOver={(e) => {
            e.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={handleDrop}
        >
          <input
            ref={fileInputRef}
            type="file"
            multiple
            accept=".md,.markdown,.txt,.docx,.pdf"
            className="hidden"
            onChange={(e) => {
              if (e.target.files && e.target.files.length > 0) {
                void onUploadFiles(e.target.files);
                e.target.value = "";
              }
            }}
          />
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              disabled={uploading}
              onClick={() => !uploading && fileInputRef.current?.click()}
              className={[
                "inline-flex items-center justify-center gap-1.5 rounded-xl border border-dashed px-3 py-2 text-xs font-medium transition disabled:opacity-50",
                dragging
                  ? "border-accent bg-accent-soft text-accent"
                  : "border-line-strong bg-subtle/40 text-ink-secondary hover:border-accent hover:bg-accent-soft/30 hover:text-accent",
              ].join(" ")}
              title={t.uploadDropHint}
            >
              {uploading ? (
                <>
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                  <span>{locale === "zh" ? "上传中..." : "Uploading..."}</span>
                </>
              ) : (
                <>
                  <Upload className="h-3.5 w-3.5" />
                  <span>{locale === "zh" ? "上传文件" : "Upload Files"}</span>
                </>
              )}
            </button>

            <button
              type="button"
              onClick={() => onOpenFeishuImport?.()}
              className="inline-flex items-center justify-center gap-1.5 rounded-xl border border-line bg-surface px-3 py-2 text-xs font-medium text-ink transition hover:border-accent-border hover:bg-accent-soft/25 dark:bg-[#141416]"
            >
              <FeishuLogo className="h-3.5 w-3.5 shrink-0" />
              <span>{locale === "zh" ? "飞书导入" : "Feishu Import"}</span>
              <span
                className={`h-1.5 w-1.5 shrink-0 rounded-full ${connectorStatusDotClass(feishuState)}`}
              />
            </button>
          </div>
        </div>

        {/* Search & Mode Tabs */}
        <div className="border-b border-line px-5 py-3 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="inline-flex rounded-lg bg-subtle p-0.5 text-[11.5px] dark:bg-[#1A1A1E] dark:border dark:border-white/[0.08]">
              <button
                type="button"
                onClick={() => setFilterMode("files")}
                className={[
                  "rounded-md px-2.5 py-1 font-medium transition",
                  filterMode === "files"
                    ? "bg-surface text-ink shadow-2xs dark:bg-[#28282E]"
                    : "text-ink-muted hover:text-ink",
                ].join(" ")}
              >
                {t.tabDocList(docs.length)}
              </button>
              <button
                type="button"
                onClick={() => setFilterMode("fts")}
                className={[
                  "inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition",
                  filterMode === "fts"
                    ? "bg-surface text-accent shadow-2xs dark:bg-[#28282E]"
                    : "text-ink-muted hover:text-ink",
                ].join(" ")}
              >
                <Sparkles className="h-3 w-3" />
                <span>{t.tabFTSSearch}</span>
              </button>
            </div>

            {filterMode === "files" && docs.length > 0 && (
              <div className="flex items-center gap-1.5 text-[11.5px]">
                <button
                  type="button"
                  onClick={() => onChangeScope([])}
                  className={[
                    "rounded-md px-2 py-0.5 font-medium transition",
                    isAllInScope
                      ? "bg-accent-soft text-accent"
                      : "text-ink-secondary hover:bg-subtle hover:text-ink",
                  ].join(" ")}
                >
                  {t.includeAll}
                </button>
                <button
                  type="button"
                  onClick={() => setOnlySelected((v) => !v)}
                  className={[
                    "rounded-md px-2 py-0.5 font-medium transition",
                    onlySelected
                      ? "bg-accent-soft text-accent"
                      : "text-ink-secondary hover:bg-subtle hover:text-ink",
                  ].join(" ")}
                >
                  {t.onlySelected}
                </button>
              </div>
            )}
          </div>

          <form onSubmit={(e) => (filterMode === "fts" ? void handleFTSSearch(e) : e.preventDefault())}>
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={
                  filterMode === "files"
                    ? t.filterFilenamePlaceholder
                    : t.ftsSearchPlaceholder
                }
                className="w-full rounded-xl border border-line bg-subtle/40 py-2 pl-9 pr-16 text-xs text-ink outline-none transition placeholder:text-ink-muted focus:border-accent focus:bg-surface dark:bg-[#1C1C20] dark:focus:bg-[#1C1C20]"
              />
              {filterMode === "fts" && (
                <button
                  type="submit"
                  disabled={ftsSearching || !query.trim()}
                  className="absolute right-1.5 top-1/2 -translate-y-1/2 rounded-lg bg-accent px-2.5 py-1 text-[11px] font-semibold text-accent-fg disabled:opacity-40"
                >
                  {ftsSearching ? "..." : t.searchBtn}
                </button>
              )}
            </div>
          </form>
        </div>

        {/* Body */}
        <div className="scrollbar-thin flex-1 overflow-y-auto px-4 py-3">
          {filterMode === "files" ? (
            filteredDocs.length === 0 ? (
              <div className="py-16 text-center text-xs text-ink-muted">
                {docs.length === 0 ? t.noDocsYet : t.noFilteredDocs}
              </div>
            ) : (
              <div className="space-y-1.5">
                {filteredDocs.map((doc) => {
                  const checked = isDocChecked(doc.id);
                  const status = doc.parse_status || "ready";
                  const isParsing = status === "pending" || status === "parsing";
                  const isFailed = status === "failed";
                  const isFeishu = doc.source_type === "feishu";
                  const feishuMeta = isFeishu ? parseFeishuSourceMeta(doc) : null;
                  const syncTimeLabel = isFeishu
                    ? formatShortTime(feishuMeta?.synced_at || doc.created_at, locale)
                    : "";
                  return (
                    <div
                      key={doc.id}
                      className={[
                        "group flex items-start gap-2.5 rounded-xl border px-3 py-2.5 transition",
                        isFailed
                          ? "border-conflict-border/70 bg-conflict-soft/20"
                          : checked
                            ? "border-accent-border/70 bg-accent-soft/25"
                            : "border-transparent bg-surface hover:border-line hover:bg-subtle/40",
                      ].join(" ")}
                    >
                      <button
                        type="button"
                        onClick={() => toggleDoc(doc.id)}
                        className={[
                          "mt-0.5 flex h-4.5 w-4.5 shrink-0 items-center justify-center rounded-md border transition",
                          checked
                            ? "border-accent bg-accent text-accent-fg"
                            : "border-line-strong bg-surface hover:border-accent",
                        ].join(" ")}
                        aria-label={t.selectDocAria(doc.title)}
                      >
                        {checked && <Check className="h-3 w-3 stroke-[2.8]" />}
                      </button>

                      <div
                        className="min-w-0 flex-1 cursor-pointer"
                        onClick={() => toggleDoc(doc.id)}
                      >
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`shrink-0 rounded border px-1 py-0.2 font-mono text-[9.5px] font-semibold uppercase ${
                              isFeishu ? "feishu-badge" : fileBadgeStyle(doc.file_type)
                            }`}
                          >
                            {isFeishu ? "FEISHU" : doc.file_type}
                          </span>
                          <span className="truncate text-[13px] font-medium text-ink">
                            {doc.title}
                          </span>
                        </div>

                        {isParsing ? (
                          (() => {
                            const prog = formatParseProgress(status, doc.parse_progress, locale);
                            return (
                              <div className="mt-1 space-y-1.5">
                                <div className="flex items-center gap-1.5 text-[11px] text-accent">
                                  <Loader2 className="h-3 w-3 shrink-0 animate-spin" />
                                  <span className="truncate">
                                    {doc.parse_progress ||
                                      (status === "pending"
                                        ? locale === "zh"
                                          ? "排队中"
                                          : "Queued"
                                        : locale === "zh"
                                          ? "解析中"
                                          : "Parsing")}
                                  </span>
                                  <span className="shrink-0 font-mono text-[10.5px] text-accent/80">
                                    {prog.percent}%
                                  </span>
                                  <span className="text-ink-muted">·</span>
                                  <span className="shrink-0 text-ink-muted">
                                    {formatFileSize(doc.file_size)}
                                  </span>
                                </div>
                                <div className="h-[2px] w-full overflow-hidden rounded-full bg-accent/15 dark:bg-white/[0.08]">
                                  <div
                                    className={[
                                      "h-full rounded-full bg-accent transition-[width] duration-300 ease-out",
                                      prog.indeterminate ? "animate-pulse" : "",
                                    ].join(" ")}
                                    style={{ width: `${prog.percent}%` }}
                                  />
                                </div>
                              </div>
                            );
                          })()
                        ) : isFailed ? (
                          <div
                            className="mt-1 flex items-center gap-1 text-[11px] text-conflict"
                            title={doc.parse_error || (locale === "zh" ? "解析失败" : "Parse failed")}
                          >
                            <AlertCircle className="h-3 w-3 shrink-0" />
                            <span className="truncate">
                              {doc.parse_error || (locale === "zh" ? "解析失败" : "Parse failed")}
                            </span>
                          </div>
                        ) : (
                          <div className="mt-1 flex items-center gap-1.5 text-[11px] text-ink-muted">
                            <span>{t.sectionsUnit(doc.section_count)}</span>
                            <span>·</span>
                            <span>{t.charsUnit(doc.char_count.toLocaleString())}</span>
                            <span>·</span>
                            {isFeishu ? (
                              <span className="truncate text-[#0F766E] dark:text-[#2DD4BF]">
                                {syncTimeLabel}
                              </span>
                            ) : (
                              <span>{formatFileSize(doc.file_size)}</span>
                            )}
                          </div>
                        )}
                      </div>

                      <div className="flex shrink-0 items-center gap-0.5 opacity-80 transition group-hover:opacity-100">
                        {isFeishu && onSyncDoc && !isParsing && (
                          <button
                            type="button"
                            disabled={syncingId === doc.id}
                            onClick={async () => {
                              setSyncingId(doc.id);
                              try {
                                await onSyncDoc(doc);
                              } finally {
                                setSyncingId("");
                              }
                            }}
                            className="rounded-lg p-1.5 text-ink-muted transition hover:bg-surface hover:text-[#0F766E] disabled:opacity-40 dark:hover:text-[#2DD4BF]"
                            title={locale === "zh" ? "同步最新" : "Sync latest"}
                            aria-label={locale === "zh" ? "同步最新" : "Sync latest"}
                          >
                            <RefreshCw
                              className={`h-3.5 w-3.5 ${syncingId === doc.id ? "animate-spin" : ""}`}
                            />
                          </button>
                        )}
                        {isFailed && onRetryDoc ? (
                          <button
                            type="button"
                            disabled={retryingId === doc.id}
                            onClick={async () => {
                              setRetryingId(doc.id);
                              try {
                                await onRetryDoc(doc);
                              } finally {
                                setRetryingId("");
                              }
                            }}
                            className="inline-flex items-center gap-1 rounded-lg border border-conflict-border bg-surface px-2 py-1 text-[11px] font-medium text-conflict transition hover:bg-conflict-soft disabled:opacity-40"
                            title={locale === "zh" ? "重新解析" : "Retry"}
                          >
                            <RotateCcw
                              className={`h-3 w-3 ${retryingId === doc.id ? "animate-spin" : ""}`}
                            />
                            <span>{locale === "zh" ? "重试" : "Retry"}</span>
                          </button>
                        ) : (
                          <button
                            type="button"
                            onClick={() => {
                              if (isParsing) {
                                toast(
                                  locale === "zh"
                                    ? `《${doc.title}》正在后台解析中，完成后可预览`
                                    : `${doc.title} is parsing in background`,
                                  "info"
                                );
                                return;
                              }
                              onPreviewSection(doc.id, doc.title);
                            }}
                            className={[
                              "rounded-lg p-1.5 transition",
                              isParsing
                                ? "cursor-not-allowed text-ink-muted/40"
                                : "text-ink-muted hover:bg-surface hover:text-accent",
                            ].join(" ")}
                            title={
                              isParsing
                                ? locale === "zh"
                                  ? "正在后台解析中"
                                  : "Parsing in progress"
                                : t.fullPreviewTip
                            }
                          >
                            <Eye className="h-3.5 w-3.5" />
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={deletingId === doc.id}
                          onClick={async () => {
                            setDeletingId(doc.id);
                            try {
                              await onDeleteDoc(doc);
                            } finally {
                              setDeletingId("");
                            }
                          }}
                          className="rounded-lg p-1.5 text-ink-muted hover:bg-conflict-soft hover:text-conflict disabled:opacity-40"
                          title={t.deleteDocTip}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )
          ) : (
            <div className="space-y-2.5">
              {ftsLatency !== null && (
                <div className="flex items-center justify-between px-1 text-[11.5px] text-ink-muted">
                  <span>{t.ftsHitsCount(ftsHits.length)}</span>
                  <span className="font-mono text-aligned">SQLite FTS5 · {ftsLatency}ms</span>
                </div>
              )}
              {ftsHits.length === 0 ? (
                <div className="py-12 text-center text-xs text-ink-muted">
                  {ftsLatency === null ? t.ftsInitialHint : t.ftsNoHits}
                </div>
              ) : (
                ftsHits.map((hit) => (
                  <button
                    key={hit.section_id}
                    type="button"
                    onClick={() => onPreviewSection(hit.doc_id, hit.doc_title, hit.section_no)}
                    className="w-full rounded-xl border border-line bg-surface p-3 text-left transition hover:border-accent-border hover:bg-accent-soft/20"
                  >
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="inline-flex min-w-0 items-center gap-1.5 font-semibold text-ink">
                        <FileText className="h-3.5 w-3.5 shrink-0 text-accent" />
                        <span className="truncate">{hit.doc_title}</span>
                      </span>
                      <span className="shrink-0 font-mono text-[11px] text-ink-muted">
                        §{hit.section_no} · L{hit.start_line}–{hit.end_line}
                      </span>
                    </div>
                    {hit.heading && hit.heading !== "正文" && (
                      <div className="mt-0.5 truncate text-[11px] font-medium text-accent">
                        {leafHeading(hit.heading)}
                      </div>
                    )}
                    <p className="mt-1.5 line-clamp-3 text-xs leading-relaxed text-ink-secondary">
                      {stripMarkdownSyntax(hit.snippet)}
                    </p>
                  </button>
                ))
              )}
            </div>
          )}
        </div>
      </aside>
    </div>
  );
}
