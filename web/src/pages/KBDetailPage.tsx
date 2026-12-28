import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  ArrowLeft,
  BookOpen,
  Compass,
  FileText,
  Layers,
  ListTree,
  Loader2,
  MessageSquareText,
  ScrollText,
  Search,
  Sparkles,
  Trash2,
  Upload,
  Zap,
} from "lucide-react";
import { api } from "@/lib/api";
import { formatBytes, formatChars, formatTime } from "@/lib/format";
import type { DocSection, DocumentItem, KnowledgeBase, SearchResponse } from "@/types";
import { MarkdownView } from "@/components/MarkdownView";
import { useToast } from "@/components/Toast";

type TabKey = "docs" | "search";
type ReaderMode = "sheet" | "sections";

function fileTypeBadgeClass(ft: string): string {
  switch (ft.toLowerCase()) {
    case "md":
      return "border-ok-border bg-ok-soft text-ok";
    case "pdf":
      return "border-danger-border bg-danger-soft text-danger";
    case "docx":
      return "border-accent-border bg-accent-soft text-accent";
    default:
      return "border-line-strong bg-subtle text-ink-secondary";
  }
}

/**
 * Pure React keyword highlighter for search snippets (zero DOM mutation).
 */
function renderHighlightedSnippet(snippet: string, rawQuery: string): ReactNode {
  const terms = rawQuery
    .trim()
    .split(/\s+/)
    .filter((t) => t.length >= 1)
    .sort((a, b) => b.length - a.length);
  if (terms.length === 0) return snippet;

  const escaped = terms.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const re = new RegExp(`(${escaped.join("|")})`, "gi");
  const parts = snippet.split(re);
  return parts.map((part, idx) =>
    idx % 2 === 1 ? (
      <mark
        key={idx}
        className="rounded bg-accent-soft px-1 py-0.2 font-semibold text-accent"
      >
        {part}
      </mark>
    ) : (
      part
    )
  );
}

export function KBDetailPage() {
  const { kbId = "" } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const { toast } = useToast();

  const [kb, setKB] = useState<KnowledgeBase | null>(null);
  const [docs, setDocs] = useState<DocumentItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);

  const [tab, setTab] = useState<TabKey>("docs");
  const [readerMode, setReaderMode] = useState<ReaderMode>("sheet");
  const [docFilter, setDocFilter] = useState("");
  const [selectedDocId, setSelectedDocId] = useState<string>("");
  const [sections, setSections] = useState<DocSection[]>([]);
  const [loadingSections, setLoadingSections] = useState(false);
  const [highlightSectionNo, setHighlightSectionNo] = useState<number>(0);
  const [confirmDeleteDocId, setConfirmDeleteDocId] = useState<string>("");

  // Instant FTS5 search state
  const [searchQuery, setSearchQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [searchResult, setSearchResult] = useState<SearchResponse | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const sectionRefs = useRef<Record<number, HTMLDivElement | null>>({});

  const loadKBAndDocs = useCallback(async () => {
    if (!kbId) return;
    setLoading(true);
    try {
      const [kbData, docList] = await Promise.all([api.getKB(kbId), api.listDocs(kbId)]);
      setKB(kbData);
      setDocs(docList);

      const paramDoc = searchParams.get("doc") ?? "";
      const paramSec = Number(searchParams.get("section") ?? "0") || 0;
      if (paramDoc && docList.some((d) => d.id === paramDoc)) {
        setSelectedDocId(paramDoc);
        setHighlightSectionNo(paramSec);
      } else if (docList.length > 0) {
        setSelectedDocId((prev) =>
          prev && docList.some((d) => d.id === prev) ? prev : docList[0].id
        );
      } else {
        setSelectedDocId("");
        setSections([]);
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载知识库失败", "error");
    } finally {
      setLoading(false);
    }
  }, [kbId, searchParams, toast]);

  useEffect(() => {
    void loadKBAndDocs();
  }, [loadKBAndDocs]);

  useEffect(() => {
    if (!kbId || !selectedDocId) {
      setSections([]);
      return;
    }
    let cancelled = false;
    setLoadingSections(true);
    api
      .getDocSections(kbId, selectedDocId)
      .then((list) => {
        if (!cancelled) {
          setSections(list);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          toast(err instanceof Error ? err.message : "加载文档章节失败", "error");
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingSections(false);
      });
    return () => {
      cancelled = true;
    };
  }, [kbId, selectedDocId, toast]);

  useEffect(() => {
    if (!highlightSectionNo || loadingSections) return;
    const el = sectionRefs.current[highlightSectionNo];
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  }, [highlightSectionNo, loadingSections, sections, readerMode]);

  const handleFilesUpload = async (fileList: FileList | File[]) => {
    const files = Array.from(fileList);
    if (files.length === 0 || !kbId) return;

    setUploading(true);
    let lastUploadedId = "";
    try {
      for (const file of files) {
        try {
          const res = await api.uploadDoc(kbId, file);
          lastUploadedId = res.data.id;
          if (res.meta.duplicate) {
            toast(`《${file.name}》内容已存在（已自动去重）`, "info");
          } else {
            toast(`《${file.name}》编目入库完成（${res.meta.latency_ms}ms）`, "success");
          }
        } catch (err) {
          toast(`《${file.name}》失败：${err instanceof Error ? err.message : "上传出错"}`, "error");
        }
      }
      const [kbData, docList] = await Promise.all([api.getKB(kbId), api.listDocs(kbId)]);
      setKB(kbData);
      setDocs(docList);
      if (lastUploadedId) {
        setTab("docs");
        setSelectedDocId(lastUploadedId);
        setHighlightSectionNo(0);
      }
    } finally {
      setUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const handleDeleteDoc = async (doc: DocumentItem, e: React.MouseEvent) => {
    e.stopPropagation();
    if (confirmDeleteDocId !== doc.id) {
      setConfirmDeleteDocId(doc.id);
      window.setTimeout(() => {
        setConfirmDeleteDocId((cur) => (cur === doc.id ? "" : cur));
      }, 3000);
      return;
    }
    setConfirmDeleteDocId("");
    try {
      await api.deleteDoc(kbId, doc.id);
      const nextDocs = docs.filter((d) => d.id !== doc.id);
      setDocs(nextDocs);
      if (selectedDocId === doc.id) {
        setSelectedDocId(nextDocs[0]?.id ?? "");
        setHighlightSectionNo(0);
      }
      const updatedKB = await api.getKB(kbId);
      setKB(updatedKB);
      toast(`已移除《${doc.title}》`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  const runSearch = async (queryText: string) => {
    const q = queryText.trim();
    if (!q || !kbId) return;
    setSearching(true);
    try {
      const res = await api.searchKB(kbId, q, 15);
      setSearchResult(res);
    } catch (err) {
      toast(err instanceof Error ? err.message : "检索失败", "error");
    } finally {
      setSearching(false);
    }
  };

  const jumpToSection = (docId: string, secNo: number) => {
    setTab("docs");
    setSelectedDocId(docId);
    setHighlightSectionNo(secNo);
    setSearchParams({ doc: docId, section: String(secNo) }, { replace: true });
    window.setTimeout(() => {
      sectionRefs.current[secNo]?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 60);
  };

  // Generate up to 5 real search suggestion chips from document headings!
  const searchSuggestions = useMemo(() => {
    const pool: string[] = [];
    for (const d of docs) {
      for (const o of d.outline) {
        const parts = o.heading.split(">");
        const leaf = parts[parts.length - 1]?.trim() ?? "";
        if (leaf && leaf !== "正文" && leaf.length >= 2 && leaf.length <= 12 && !pool.includes(leaf)) {
          pool.push(leaf);
        }
        if (pool.length >= 5) return pool;
      }
    }
    return pool;
  }, [docs]);

  const filteredDocs = docFilter.trim()
    ? docs.filter((d) => d.title.toLowerCase().includes(docFilter.trim().toLowerCase()))
    : docs;

  const selectedDoc = docs.find((d) => d.id === selectedDocId) ?? null;
  const isFastPath = kb && kb.total_chars > 0 && kb.total_chars < 8000;

  return (
    <div
      className="relative flex h-full min-h-0 flex-col bg-surface"
      onDragOver={(e) => {
        e.preventDefault();
        setDragging(true);
      }}
      onDragLeave={(e) => {
        if (e.currentTarget === e.target) setDragging(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setDragging(false);
        if (e.dataTransfer.files?.length) {
          void handleFilesUpload(e.dataTransfer.files);
        }
      }}
    >
      {/* Full-window Drop Overlay */}
      {dragging && (
        <div className="pointer-events-none absolute inset-3 z-30 flex flex-col items-center justify-center rounded-2xl border-2 border-dashed border-accent bg-accent-soft/90 text-accent backdrop-blur-xs">
          <Upload className="mb-2 h-8 w-8 animate-bounce" />
          <div className="text-base font-bold">松开即可导入并即时建立全文索引</div>
          <div className="mt-1 text-xs opacity-80">支持 Markdown / DOCX（含表格）/ PDF / TXT</div>
        </div>
      )}

      {/* Top Masthead */}
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-3.5">
        <div className="flex min-w-0 items-center gap-3">
          <Link
            to="/kb"
            className="rounded-xl border border-line bg-elevated p-2 text-ink-secondary transition hover:border-line-strong hover:text-ink"
            title="返回知识藏书"
          >
            <ArrowLeft className="h-4 w-4" />
          </Link>

          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h1 className="truncate text-base font-bold tracking-tight text-ink">
                {kb?.name ?? "加载中..."}
              </h1>
              {kb && kb.doc_count > 0 && (
                <span
                  className={[
                    "hidden items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium sm:inline-flex",
                    isFastPath
                      ? "border-ok-border bg-ok-soft text-ok"
                      : "border-accent-border bg-accent-soft text-accent",
                  ].join(" ")}
                >
                  {isFastPath ? <Zap className="h-2.5 w-2.5" /> : <Compass className="h-2.5 w-2.5" />}
                  {isFastPath ? "Fast Path" : "Agentic"}
                </span>
              )}
            </div>
            {kb && (
              <div className="mt-0.5 text-xs text-ink-muted">
                共 {kb.doc_count} 篇文档 · {formatChars(kb.total_chars)}
              </div>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {/* Segmented View Switch */}
          <div className="flex rounded-xl border border-line bg-subtle/70 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setTab("docs")}
              className={[
                "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition",
                tab === "docs"
                  ? "bg-elevated text-accent shadow-2xs"
                  : "text-ink-secondary hover:text-ink",
              ].join(" ")}
            >
              <BookOpen className="h-3.5 w-3.5" />
              <span>阅读与目录</span>
            </button>
            <button
              type="button"
              onClick={() => setTab("search")}
              className={[
                "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition",
                tab === "search"
                  ? "bg-elevated text-accent shadow-2xs"
                  : "text-ink-secondary hover:text-ink",
              ].join(" ")}
            >
              <Search className="h-3.5 w-3.5" />
              <span>FTS5 毫秒检索</span>
            </button>
          </div>

          {kb && kb.doc_count > 0 && (
            <Link
              to={`/chat?kb=${encodeURIComponent(kb.id)}`}
              className="inline-flex items-center gap-1.5 rounded-xl border border-accent-border bg-accent-soft px-3 py-2 text-xs font-semibold text-accent transition hover:bg-accent hover:text-accent-fg"
            >
              <MessageSquareText className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">向此库提问</span>
            </Link>
          )}

          <input
            ref={fileInputRef}
            type="file"
            multiple
            accept=".md,.markdown,.txt,.docx,.pdf"
            className="hidden"
            onChange={(e) => {
              if (e.target.files) void handleFilesUpload(e.target.files);
            }}
          />
          <button
            type="button"
            disabled={uploading}
            onClick={() => fileInputRef.current?.click()}
            className="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:opacity-50"
          >
            {uploading ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Upload className="h-3.5 w-3.5" />
            )}
            <span>{uploading ? "编目中..." : "上传文档"}</span>
          </button>
        </div>
      </header>

      {/* Main Workspace */}
      {tab === "docs" ? (
        <div className="flex min-h-0 flex-1">
          {/* Left Pane: Document Catalog + Quick Drop Box */}
          <aside className="flex w-64 shrink-0 flex-col border-r border-line bg-subtle/30 lg:w-72">
            {/* Tactile Mini Dropzone */}
            <div className="border-b border-line p-3 space-y-2.5">
              <button
                type="button"
                onClick={() => fileInputRef.current?.click()}
                disabled={uploading}
                className="flex w-full items-center justify-center gap-2 rounded-xl border border-dashed border-line-strong bg-elevated/80 px-3 py-2.5 text-xs text-ink-secondary transition hover:border-accent hover:bg-accent-soft/40 hover:text-accent"
              >
                <Upload className="h-3.5 w-3.5" />
                <span>拖入文件或点击导入</span>
              </button>

              <div className="flex items-center gap-2 rounded-xl border border-line bg-elevated px-2.5 py-1.5 text-xs focus-within:border-accent">
                <Search className="h-3.5 w-3.5 text-ink-muted" />
                <input
                  type="text"
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder="过滤文档标题..."
                  className="w-full bg-transparent text-ink outline-none placeholder:text-ink-muted"
                />
              </div>
            </div>

            <div className="scrollbar-thin flex-1 space-y-1 overflow-y-auto p-2.5">
              {loading ? (
                <div className="space-y-2 p-1">
                  {[1, 2, 3].map((n) => (
                    <div key={n} className="h-14 animate-pulse rounded-xl bg-subtle" />
                  ))}
                </div>
              ) : filteredDocs.length === 0 ? (
                <div className="px-4 py-10 text-center text-xs leading-relaxed text-ink-muted">
                  {docs.length === 0
                    ? "尚未收录文档。支持上传 .md / .docx / .pdf / .txt"
                    : "没有匹配的文档"}
                </div>
              ) : (
                filteredDocs.map((doc) => {
                  const active = doc.id === selectedDocId;
                  const confirming = confirmDeleteDocId === doc.id;
                  return (
                    <div
                      key={doc.id}
                      onClick={() => {
                        setSelectedDocId(doc.id);
                        setHighlightSectionNo(0);
                      }}
                      className={[
                        "group relative flex cursor-pointer items-start justify-between gap-2 rounded-xl border p-2.5 text-xs transition-all",
                        active
                          ? "border-accent-border bg-elevated text-ink shadow-card"
                          : "border-transparent text-ink-secondary hover:bg-elevated/70 hover:text-ink",
                      ].join(" ")}
                    >
                      {active && (
                        <span className="absolute left-0 top-2.5 bottom-2.5 w-1 rounded-r-full bg-accent" />
                      )}
                      <div className="min-w-0 flex-1 pl-1">
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`shrink-0 rounded border px-1.5 py-0.2 font-mono text-[10px] font-semibold uppercase ${fileTypeBadgeClass(
                              doc.file_type
                            )}`}
                          >
                            {doc.file_type}
                          </span>
                          <span className="truncate font-semibold text-ink">{doc.title}</span>
                        </div>
                        <div className="mt-1.5 flex items-center gap-1.5 text-[11px] text-ink-muted">
                          <span>{formatChars(doc.char_count)}</span>
                          <span>·</span>
                          <span>{doc.section_count} 节</span>
                          <span>·</span>
                          <span>{formatBytes(doc.file_size)}</span>
                        </div>
                      </div>

                      <button
                        type="button"
                        onClick={(e) => void handleDeleteDoc(doc, e)}
                        className={[
                          "shrink-0 rounded-lg px-1.5 py-1 text-[11px] transition",
                          confirming
                            ? "bg-danger text-white opacity-100"
                            : "text-ink-muted opacity-0 hover:bg-danger-soft hover:text-danger group-hover:opacity-100",
                        ].join(" ")}
                        title={confirming ? "再次点击确认删除" : "删除文档"}
                      >
                        {confirming ? "确认?" : <Trash2 className="h-3.5 w-3.5" />}
                      </button>
                    </div>
                  );
                })
              )}
            </div>
          </aside>

          {/* Center Editorial Reader + Right Outline */}
          <div className="flex min-w-0 flex-1 bg-canvas/35">
            {selectedDoc ? (
              <>
                <div className="scrollbar-thin min-w-0 flex-1 overflow-y-auto px-5 py-6 md:px-10">
                  <div className="mx-auto max-w-3xl">
                    {/* Document Masthead */}
                    <div className="mb-5 flex flex-wrap items-start justify-between gap-3 border-b border-line pb-4">
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span
                            className={`rounded border px-2 py-0.5 font-mono text-[10px] font-semibold uppercase ${fileTypeBadgeClass(
                              selectedDoc.file_type
                            )}`}
                          >
                            {selectedDoc.file_type}
                          </span>
                          <span className="text-xs text-ink-muted">
                            收录于 {formatTime(selectedDoc.created_at)}
                          </span>
                        </div>
                        <h2 className="mt-2 text-xl font-bold tracking-tight text-ink">
                          {selectedDoc.title}
                        </h2>
                        <div className="mt-1 text-xs text-ink-muted">
                          全文 {formatChars(selectedDoc.char_count)} · 自然切分为{" "}
                          {selectedDoc.section_count} 个章节
                        </div>
                      </div>

                      {/* Reading Mode Switch */}
                      <div className="flex rounded-lg border border-line bg-elevated p-0.5 text-[11px]">
                        <button
                          type="button"
                          onClick={() => setReaderMode("sheet")}
                          className={[
                            "inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition",
                            readerMode === "sheet"
                              ? "bg-accent-soft text-accent"
                              : "text-ink-muted hover:text-ink",
                          ].join(" ")}
                          title="像阅读完整书页一样连贯浏览全文"
                        >
                          <ScrollText className="h-3 w-3" />
                          <span>书页全文</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => setReaderMode("sections")}
                          className={[
                            "inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition",
                            readerMode === "sections"
                              ? "bg-accent-soft text-accent"
                              : "text-ink-muted hover:text-ink",
                          ].join(" ")}
                          title="查看 Agent 检索与引用的自然章节边界"
                        >
                          <Layers className="h-3 w-3" />
                          <span>章节拆解</span>
                        </button>
                      </div>
                    </div>

                    {/* Reader Body */}
                    {loadingSections ? (
                      <div className="flex items-center justify-center gap-2 py-16 text-xs text-ink-muted">
                        <Loader2 className="h-4 w-4 animate-spin text-accent" />
                        <span>正在展开书页...</span>
                      </div>
                    ) : readerMode === "sheet" ? (
                      /* Mode A: Continuous Paper Sheet */
                      <article className="rounded-2xl border border-line bg-elevated px-6 py-7 shadow-card md:px-10 md:py-9">
                        {sections.map((sec, idx) => {
                          const highlighted = highlightSectionNo === sec.section_no;
                          return (
                            <div
                              key={sec.id}
                              ref={(el) => {
                                sectionRefs.current[sec.section_no] = el;
                              }}
                              className={[
                                "scroll-mt-6 transition-all",
                                idx > 0 ? "mt-6 border-t border-line/50 pt-6" : "",
                                highlighted
                                  ? "-mx-4 rounded-xl border border-accent-border bg-accent-soft/40 px-4 py-3"
                                  : "",
                              ].join(" ")}
                            >
                              {highlighted && (
                                <div className="mb-2 inline-flex items-center gap-1.5 rounded-full bg-accent px-2.5 py-0.5 text-[10px] font-semibold text-accent-fg">
                                  <Sparkles className="h-2.5 w-2.5" />
                                  <span>已定位章节 #{sec.section_no}</span>
                                </div>
                              )}
                              <MarkdownView content={sec.content} />
                            </div>
                          );
                        })}
                      </article>
                    ) : (
                      /* Mode B: Distinct Section Cards */
                      <div className="space-y-4">
                        {sections.map((sec) => {
                          const highlighted = highlightSectionNo === sec.section_no;
                          return (
                            <div
                              key={sec.id}
                              ref={(el) => {
                                sectionRefs.current[sec.section_no] = el;
                              }}
                              className={[
                                "scroll-mt-6 rounded-2xl border bg-elevated p-5 shadow-card transition",
                                highlighted
                                  ? "border-accent ring-2 ring-accent-soft"
                                  : "border-line",
                              ].join(" ")}
                            >
                              <div className="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-line/70 pb-2 text-[11px]">
                                <div className="flex items-center gap-2">
                                  <span className="rounded-md bg-accent-soft px-2 py-0.5 font-mono font-semibold text-accent">
                                    § {sec.section_no}
                                  </span>
                                  <span className="font-semibold text-ink">{sec.heading}</span>
                                </div>
                                <span className="font-mono text-ink-muted">
                                  行 {sec.start_line}–{sec.end_line} · {sec.char_count} 字
                                </span>
                              </div>
                              <MarkdownView content={sec.content} />
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                </div>

                {/* Right Hierarchical TOC */}
                {selectedDoc.outline.length > 1 && (
                  <aside className="scrollbar-thin hidden w-60 shrink-0 overflow-y-auto border-l border-line bg-surface/80 p-4 xl:block">
                    <div className="mb-3 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                      <ListTree className="h-3.5 w-3.5 text-accent" />
                      <span>章节目录 ({selectedDoc.outline.length})</span>
                    </div>
                    <div className="space-y-0.5 border-l border-line pl-2">
                      {selectedDoc.outline.map((item) => {
                        const active = highlightSectionNo === item.section_no;
                        const leafTitle =
                          item.heading.split(">").pop()?.trim() || item.heading;
                        const indent =
                          item.level >= 3 ? "pl-5" : item.level === 2 ? "pl-2.5" : "pl-1";
                        return (
                          <button
                            key={item.section_no}
                            type="button"
                            onClick={() => jumpToSection(selectedDoc.id, item.section_no)}
                            title={`${item.heading} (${item.char_count} 字)`}
                            className={[
                              `block w-full truncate rounded-lg py-1.5 pr-2 text-left text-xs transition ${indent}`,
                              active
                                ? "bg-accent-soft font-semibold text-accent"
                                : "text-ink-secondary hover:bg-subtle hover:text-ink",
                            ].join(" ")}
                          >
                            <span className="mr-1.5 font-mono text-[10px] opacity-60">
                              {item.section_no}.
                            </span>
                            {leafTitle}
                          </button>
                        );
                      })}
                    </div>
                  </aside>
                )}
              </>
            ) : (
              <div className="paper-grid flex flex-1 flex-col items-center justify-center p-10 text-center">
                <div className="mb-3 flex h-14 w-14 items-center justify-center rounded-2xl border border-line bg-elevated text-accent shadow-card">
                  <FileText className="h-6 w-6" />
                </div>
                <div className="text-base font-bold text-ink">把文档拖入此处开始阅读</div>
                <p className="mt-1.5 max-w-sm text-xs leading-relaxed text-ink-secondary">
                  支持 `.md`、`.docx`（自动还原标题层级与 Markdown 表格）、`.pdf` 与 `.txt`，无需后台排队，毫秒级完成章节编目。
                </p>
                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  className="mt-5 inline-flex items-center gap-2 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card hover:bg-accent-hover"
                >
                  <Upload className="h-3.5 w-3.5" />
                  <span>选择本地文件</span>
                </button>
              </div>
            )}
          </div>
        </div>
      ) : (
        /* Tab 2: Spotlight-style Instant FTS5 Search Bench */
        <div className="scrollbar-thin flex-1 overflow-y-auto bg-canvas/30 p-6 md:p-10">
          <div className="mx-auto max-w-3xl">
            <div className="mb-5 text-center">
              <h2 className="text-lg font-bold text-ink">SQLite FTS5 全文检索引擎测试台</h2>
              <p className="mt-1 text-xs text-ink-secondary">
                支持中英文双字词项（Bigram）BM25 排序与单字兜底，实时检验 Agent 在当前库中的召回精度。
              </p>
            </div>

            <form
              onSubmit={(e) => {
                e.preventDefault();
                void runSearch(searchQuery);
              }}
              className="flex gap-2"
            >
              <div className="flex flex-1 items-center gap-2.5 rounded-2xl border border-line-strong bg-elevated px-4 py-3 shadow-card transition focus-within:border-accent">
                <Search className="h-4 w-4 text-accent" />
                <input
                  type="text"
                  autoFocus
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder="输入关键词、短语或自然语言问句..."
                  className="w-full bg-transparent text-sm text-ink outline-none placeholder:text-ink-muted"
                />
              </div>
              <button
                type="submit"
                disabled={searching || !searchQuery.trim()}
                className="rounded-2xl bg-accent px-6 text-sm font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:opacity-50"
              >
                {searching ? "检索中..." : "检索"}
              </button>
            </form>

            {/* Quick Suggestion Chips */}
            {searchSuggestions.length > 0 && (
              <div className="mt-3 flex flex-wrap items-center gap-1.5 text-xs">
                <span className="text-ink-muted">快捷试搜：</span>
                {searchSuggestions.map((kw) => (
                  <button
                    key={kw}
                    type="button"
                    onClick={() => {
                      setSearchQuery(kw);
                      void runSearch(kw);
                    }}
                    className="rounded-full border border-line bg-elevated px-2.5 py-1 text-ink-secondary transition hover:border-accent-border hover:bg-accent-soft hover:text-accent"
                  >
                    {kw}
                  </button>
                ))}
              </div>
            )}

            {searchResult && (
              <div className="mt-6">
                <div className="mb-3 flex items-center justify-between text-xs text-ink-secondary">
                  <span>
                    「<strong className="text-ink">{searchResult.query}</strong>」命中{" "}
                    <strong className="text-ink">{searchResult.total}</strong> 个自然章节
                  </span>
                  <span className="rounded-full border border-ok-border bg-ok-soft px-2.5 py-0.5 font-mono font-medium text-ok">
                    {searchResult.latency_ms} ms · FTS5 BM25
                  </span>
                </div>

                {searchResult.hits.length === 0 ? (
                  <div className="rounded-2xl border border-dashed border-line-strong bg-elevated p-12 text-center text-sm text-ink-muted">
                    未找到匹配章节，试试缩短关键词或换用文档中的核心术语
                  </div>
                ) : (
                  <div className="space-y-3">
                    {searchResult.hits.map((hit, idx) => (
                      <div
                        key={hit.section_id}
                        onClick={() => jumpToSection(hit.doc_id, hit.section_no)}
                        className="group cursor-pointer rounded-2xl border border-line bg-elevated p-4.5 shadow-card transition hover:border-accent-border hover:shadow-float"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                          <div className="flex min-w-0 items-center gap-2 font-semibold text-ink">
                            <span className="rounded-md bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] text-accent">
                              #{idx + 1}
                            </span>
                            <span className="truncate">{hit.doc_title}</span>
                            <span className="text-ink-muted">›</span>
                            <span className="truncate text-accent">{hit.heading}</span>
                          </div>
                          <span className="font-mono text-[11px] text-ink-muted">
                            §{hit.section_no} · 行 {hit.start_line}–{hit.end_line} · score{" "}
                            {hit.score.toFixed(2)}
                          </span>
                        </div>
                        <p className="mt-2.5 whitespace-pre-wrap text-xs leading-relaxed text-ink-secondary">
                          {renderHighlightedSnippet(hit.snippet, searchResult.query)}
                        </p>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
