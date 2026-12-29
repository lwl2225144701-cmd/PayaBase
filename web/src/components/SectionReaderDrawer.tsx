import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  ChevronDown,
  Code2,
  Copy,
  Download,
  Eye,
  ListTree,
  Maximize2,
  Minimize2,
  RefreshCw,
  X,
} from "lucide-react";
import { api } from "@/lib/api";
import type { DocumentItem } from "@/types";
import { MarkdownView, slugifyHeading } from "./MarkdownView";

export interface SectionReaderTarget {
  kbId: string;
  kbName?: string;
  docId: string;
  docTitle: string;
  sectionNo?: number;
  startLine?: number;
  endLine?: number;
  marker?: string;
}

interface SectionReaderDrawerProps {
  target: SectionReaderTarget | null;
  onClose: () => void;
}

interface TocHeading {
  id: string;
  level: number;
  text: string;
  line: number;
}

function extractTocHeadings(md: string, prefix: string): TocHeading[] {
  const lines = md.split("\n");
  const out: TocHeading[] = [];
  const seen = new Map<string, number>();
  let inFence = false;

  lines.forEach((raw, idx) => {
    const trimmed = raw.trim();
    if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
      inFence = !inFence;
      return;
    }
    if (inFence) return;
    const m = /^(#{1,4})\s+(.+?)\s*#*$/.exec(trimmed);
    if (!m) return;
    const level = m[1].length;
    const text = m[2].trim();
    const base = slugifyHeading(text) || "section";
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    const id = count === 0 ? `${prefix}-${base}` : `${prefix}-${base}-${count}`;
    out.push({ id, level, text, line: idx + 1 });
  });
  return out;
}

function formatFileTypeLabel(ft?: string): string {
  switch ((ft || "").toLowerCase()) {
    case "md":
    case "markdown":
      return "Markdown";
    case "pdf":
      return "PDF";
    case "docx":
      return "Word";
    case "txt":
      return "Plain Text";
    default:
      return "Document";
  }
}

export function SectionReaderDrawer({ target, onClose }: SectionReaderDrawerProps) {
  const [doc, setDoc] = useState<DocumentItem | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [viewMode, setViewMode] = useState<"preview" | "source">("preview");
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [tocOpen, setTocOpen] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [copied, setCopied] = useState(false);

  const modeMenuRef = useRef<HTMLDivElement>(null);
  const highlightRef = useRef<HTMLDivElement>(null);
  const sourceLineRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  const loadDocument = useCallback(async () => {
    if (!target) return;
    setLoading(true);
    setError("");
    try {
      const fullDoc = await api.getDoc(target.kbId, target.docId);
      setDoc(fullDoc);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载文档全文失败");
    } finally {
      setLoading(false);
    }
  }, [target]);

  useEffect(() => {
    if (!target) {
      setDoc(null);
      return;
    }
    setViewMode("preview");
    setModeMenuOpen(false);
    void loadDocument();
  }, [target, loadDocument]);

  useEffect(() => {
    if (!target) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (modeMenuOpen) setModeMenuOpen(false);
        else onClose();
      }
    };
    const onDown = (e: MouseEvent) => {
      if (modeMenuRef.current && !modeMenuRef.current.contains(e.target as Node)) {
        setModeMenuOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onDown);
    };
  }, [target, modeMenuOpen, onClose]);

  // Resolve cited line range when opened via [Sn] -> Open Section
  const highlightRange = useMemo(() => {
    if (!target || !doc) return null;
    if (target.startLine && target.startLine > 0) {
      return {
        start: target.startLine,
        end: Math.max(target.startLine, target.endLine ?? target.startLine),
        sectionNo: target.sectionNo,
        marker: target.marker,
      };
    }
    if (target.sectionNo && target.sectionNo > 0 && doc.outline?.length) {
      const item = doc.outline.find((o) => o.section_no === target.sectionNo);
      if (item) {
        return {
          start: item.start_line,
          end: Math.max(item.start_line, item.end_line),
          sectionNo: item.section_no,
          marker: target.marker,
        };
      }
    }
    return null;
  }, [target, doc]);

  // Split full Markdown cleanly along [start, end] line range ONLY when citing a passage.
  // Keeps 100% lossless full document flow with zero card fragmentation.
  const fullMD = doc?.content_md ?? "";
  const allLines = useMemo(() => (fullMD ? fullMD.split("\n") : []), [fullMD]);

  const segments = useMemo(() => {
    if (!fullMD || !highlightRange) return null;
    const startIdx = Math.max(0, Math.min(allLines.length - 1, highlightRange.start - 1));
    const endIdx = Math.max(startIdx, Math.min(allLines.length - 1, highlightRange.end - 1));
    return {
      before: allLines.slice(0, startIdx).join("\n"),
      focus: allLines.slice(startIdx, endIdx + 1).join("\n"),
      after: allLines.slice(endIdx + 1).join("\n"),
    };
  }, [fullMD, allLines, highlightRange]);

  const headingPrefix = `doc-${target?.docId?.slice(0, 8) ?? "v"}`;
  const tocItems = useMemo(
    () => (fullMD ? extractTocHeadings(fullMD, headingPrefix) : []),
    [fullMD, headingPrefix]
  );

  // Auto-scroll smoothly to highlighted citation once document renders
  useEffect(() => {
    if (loading || !highlightRange) return;
    const timer = window.setTimeout(() => {
      const el = viewMode === "source" ? sourceLineRef.current : highlightRef.current;
      el?.scrollIntoView({ behavior: "smooth", block: "center" });
    }, 80);
    return () => window.clearTimeout(timer);
  }, [loading, highlightRange, viewMode]);

  if (!target) return null;

  const breadcrumbPath = target.kbName
    ? `${target.kbName} / ${doc?.title || target.docTitle}`
    : doc?.title || target.docTitle;

  const handleCopyAll = () => {
    if (!fullMD) return;
    void navigator.clipboard?.writeText(fullMD);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1600);
  };

  const handleDownloadMD = () => {
    if (!fullMD) return;
    const base = (doc?.title || target.docTitle).replace(/[/\\?%*:|"<>]/g, "_");
    const fname = base.endsWith(".md") ? base : `${base}.md`;
    const blob = new Blob([fullMD], { type: "text/markdown;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = fname;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const jumpToHeading = (item: TocHeading) => {
    if (viewMode === "source") {
      const el = scrollRef.current?.querySelector(`[data-source-line="${item.line}"]`);
      el?.scrollIntoView({ behavior: "smooth", block: "start" });
      return;
    }
    const el = document.getElementById(item.id);
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end bg-black/25 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <aside
        className={[
          "flex h-full w-full flex-col border-l border-line bg-surface shadow-float transition-[max-width] duration-200",
          expanded ? "max-w-[100vw]" : "max-w-[900px]",
        ].join(" ")}
        onClick={(e) => e.stopPropagation()}
      >
        {/* Minimalist Editorial Top Bar (inspired by Typora / clean Markdown previewer) */}
        <header className="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-line/80 bg-surface px-4 md:px-6">
          <div className="min-w-0 flex items-center gap-2">
            <span
              className="truncate text-[13px] font-medium text-ink-secondary"
              title={breadcrumbPath}
            >
              {breadcrumbPath}
            </span>
            {highlightRange?.marker && (
              <span className="shrink-0 rounded-md bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] font-semibold text-accent">
                [{highlightRange.marker}] L{highlightRange.start}–{highlightRange.end}
              </span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <span className="hidden pr-1 text-[12.5px] font-medium text-ink-muted sm:inline">
              {formatFileTypeLabel(doc?.file_type)}
            </span>

            {/* Refresh */}
            <button
              type="button"
              onClick={() => void loadDocument()}
              disabled={loading}
              className="rounded-lg p-1.5 text-ink-secondary transition hover:bg-subtle hover:text-ink disabled:opacity-40"
              title="重新加载文档"
              aria-label="重新加载文档"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
            </button>

            {/* "M ⌄" Preview / Source / Export Menu */}
            <div ref={modeMenuRef} className="relative">
              <button
                type="button"
                onClick={() => setModeMenuOpen((v) => !v)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-surface px-2 py-1 text-xs font-semibold text-ink transition hover:border-line-strong hover:bg-subtle/60"
                title="切换预览模式与导出选项"
              >
                <span className="inline-flex h-4.5 w-4.5 items-center justify-center rounded border border-line-strong bg-subtle/80 font-mono text-[10px] font-bold text-ink">
                  {viewMode === "preview" ? "M" : "</>"}
                </span>
                <ChevronDown className="h-3.5 w-3.5 text-ink-muted" />
              </button>

              {modeMenuOpen && (
                <div className="animate-pop-in absolute right-0 top-full z-40 mt-1.5 w-48 rounded-xl border border-line bg-surface p-1.5 shadow-popover text-xs">
                  <button
                    type="button"
                    onClick={() => {
                      setViewMode("preview");
                      setModeMenuOpen(false);
                    }}
                    className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 transition ${
                      viewMode === "preview"
                        ? "bg-accent-soft font-semibold text-accent"
                        : "text-ink-secondary hover:bg-subtle hover:text-ink"
                    }`}
                  >
                    <span className="inline-flex items-center gap-2">
                      <Eye className="h-3.5 w-3.5" />
                      <span>全文排版预览</span>
                    </span>
                    {viewMode === "preview" && <Check className="h-3.5 w-3.5" />}
                  </button>

                  <button
                    type="button"
                    onClick={() => {
                      setViewMode("source");
                      setModeMenuOpen(false);
                    }}
                    className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 transition ${
                      viewMode === "source"
                        ? "bg-accent-soft font-semibold text-accent"
                        : "text-ink-secondary hover:bg-subtle hover:text-ink"
                    }`}
                  >
                    <span className="inline-flex items-center gap-2">
                      <Code2 className="h-3.5 w-3.5" />
                      <span>源码视图（行号）</span>
                    </span>
                    {viewMode === "source" && <Check className="h-3.5 w-3.5" />}
                  </button>

                  <div className="my-1 border-t border-line" />

                  <button
                    type="button"
                    onClick={() => {
                      handleCopyAll();
                      setModeMenuOpen(false);
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-ink-secondary transition hover:bg-subtle hover:text-ink"
                  >
                    {copied ? (
                      <Check className="h-3.5 w-3.5 text-aligned" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                    <span>{copied ? "已复制全文" : "复制全文 Markdown"}</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => {
                      handleDownloadMD();
                      setModeMenuOpen(false);
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-ink-secondary transition hover:bg-subtle hover:text-ink"
                  >
                    <Download className="h-3.5 w-3.5" />
                    <span>下载 .md 文件</span>
                  </button>
                </div>
              )}
            </div>

            {/* TOC Outline Toggle */}
            {tocItems.length > 1 && (
              <button
                type="button"
                onClick={() => setTocOpen((v) => !v)}
                className={`rounded-lg p-1.5 transition ${
                  tocOpen
                    ? "bg-accent-soft text-accent"
                    : "text-ink-secondary hover:bg-subtle hover:text-ink"
                }`}
                title="显示 / 隐藏目录大纲"
                aria-label="目录大纲"
              >
                <ListTree className="h-4 w-4" />
              </button>
            )}

            {/* Fullscreen / Drawer Width Toggle */}
            <button
              type="button"
              onClick={() => setExpanded((v) => !v)}
              className="rounded-lg p-1.5 text-ink-secondary transition hover:bg-subtle hover:text-ink"
              title={expanded ? "还原侧滑阅读宽度" : "全屏沉浸阅读"}
              aria-label="切换全屏阅读"
            >
              {expanded ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
            </button>

            <button
              type="button"
              onClick={onClose}
              className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink"
              title="关闭文档预览"
              aria-label="关闭文档预览"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </header>

        {/* Main Reader Body: Optional TOC Sidebar + Continuous Full-Document Canvas */}
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {/* Collapsible TOC Outline */}
          {tocOpen && tocItems.length > 0 && (
            <nav
              className="scrollbar-thin hidden w-60 shrink-0 overflow-y-auto border-r border-line/80 bg-subtle/25 px-3 py-5 sm:block"
              aria-label="文档目录"
            >
              <div className="mb-2.5 px-2 text-[11px] font-bold uppercase tracking-wider text-ink-muted">
                文档目录（{tocItems.length}）
              </div>
              <div className="space-y-0.5">
                {tocItems.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => jumpToHeading(item)}
                    style={{ paddingLeft: `${Math.max(0, item.level - 1) * 12 + 8}px` }}
                    className="block w-full truncate rounded-lg py-1.5 pr-2 text-left text-[12.5px] text-ink-secondary transition hover:bg-subtle hover:text-accent"
                    title={item.text}
                  >
                    {item.text}
                  </button>
                ))}
              </div>
            </nav>
          )}

          {/* Seamless Full-Document Reading Area */}
          <div ref={scrollRef} className="scrollbar-thin flex-1 overflow-y-auto bg-surface">
            {loading ? (
              <div className="mx-auto max-w-[780px] space-y-4 px-7 py-10 md:px-12">
                <div className="h-8 w-2/3 animate-pulse rounded-lg bg-subtle" />
                <div className="h-24 w-full animate-pulse rounded-lg bg-subtle/70" />
                <div className="h-4 w-full animate-pulse rounded bg-subtle/60" />
                <div className="h-4 w-5/6 animate-pulse rounded bg-subtle/60" />
                <div className="h-4 w-4/6 animate-pulse rounded bg-subtle/60" />
              </div>
            ) : error ? (
              <div className="mx-auto max-w-[780px] px-7 py-10 md:px-12">
                <div className="rounded-xl border border-conflict-border bg-conflict-soft p-4 text-xs text-conflict">
                  {error}
                </div>
              </div>
            ) : !fullMD ? (
              <div className="py-20 text-center text-xs text-ink-muted">文档内容为空</div>
            ) : viewMode === "source" ? (
              /* Raw Markdown Source View with crisp line numbers */
              <div className="mx-auto max-w-[920px] px-4 py-6 md:px-8">
                <div className="overflow-x-auto rounded-xl border border-line bg-[var(--hl-bg)] py-3 font-mono text-[13px] leading-6">
                  {allLines.map((line, i) => {
                    const lineNo = i + 1;
                    const inHighlight =
                      highlightRange !== null &&
                      lineNo >= highlightRange.start &&
                      lineNo <= highlightRange.end;
                    const isFirstHighlight =
                      highlightRange !== null && lineNo === highlightRange.start;
                    return (
                      <div
                        key={lineNo}
                        ref={isFirstHighlight ? sourceLineRef : undefined}
                        data-source-line={lineNo}
                        className={[
                          "flex px-3",
                          inHighlight ? "bg-accent-soft/75 border-l-2 border-accent" : "",
                        ].join(" ")}
                      >
                        <span className="w-11 shrink-0 select-none pr-4 text-right text-[11.5px] text-ink-muted/80">
                          {lineNo}
                        </span>
                        <span className="whitespace-pre-wrap break-words text-ink">
                          {line || " "}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            ) : (
              /* Continuous Editorial Full-Document Preview */
              <article className="mx-auto max-w-[800px] px-6 py-8 md:px-12 md:py-10">
                {segments ? (
                  <>
                    {segments.before && (
                      <MarkdownView
                        content={segments.before}
                        variant="document"
                        headingPrefix={headingPrefix}
                      />
                    )}
                    <div
                      ref={highlightRef}
                      className="my-5 -mx-4 rounded-r-xl border-l-[3px] border-accent bg-accent-soft/35 px-4 py-3 transition"
                    >
                      <div className="mb-2 flex items-center gap-2 text-[11.5px] font-semibold text-accent">
                        {highlightRange?.marker && (
                          <span className="rounded bg-accent px-1.5 py-0.2 font-mono text-[10.5px] text-accent-fg">
                            [{highlightRange.marker}]
                          </span>
                        )}
                        <span>
                          引用定位
                          {highlightRange?.sectionNo ? ` · §${highlightRange.sectionNo}` : ""}
                          {highlightRange ? ` · L${highlightRange.start}–${highlightRange.end}` : ""}
                        </span>
                      </div>
                      <MarkdownView
                        content={segments.focus}
                        variant="document"
                        headingPrefix={headingPrefix}
                      />
                    </div>
                    {segments.after && (
                      <MarkdownView
                        content={segments.after}
                        variant="document"
                        headingPrefix={headingPrefix}
                      />
                    )}
                  </>
                ) : (
                  <MarkdownView
                    content={fullMD}
                    variant="document"
                    headingPrefix={headingPrefix}
                  />
                )}

                {/* Quiet Editorial End Meta */}
                {doc && (
                  <footer className="mt-12 flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-4 text-[12px] text-ink-muted">
                    <span>
                      共 {doc.char_count.toLocaleString()} 字 · {doc.section_count} 个自然章节 ·{" "}
                      {allLines.length} 行
                    </span>
                    <button
                      type="button"
                      onClick={() => scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" })}
                      className="font-medium text-ink-secondary hover:text-accent"
                    >
                      回到顶部 ↑
                    </button>
                  </footer>
                )}
              </article>
            )}
          </div>
        </div>
      </aside>
    </div>
  );
}
