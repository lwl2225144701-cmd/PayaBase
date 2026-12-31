import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  Code2,
  Copy,
  Download,
  ListTree,
  Loader2,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  RefreshCw,
  RotateCcw,
  X,
} from "lucide-react";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { formatParseProgress } from "@/lib/parseProgress";
import type { DocumentItem } from "@/types";
import { MarkdownView, slugifyHeading } from "./MarkdownView";
import { useToast } from "./Toast";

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
  onDocReparsed?: () => void;
}

interface TocHeading {
  id: string;
  level: number;
  text: string;
  fullText?: string;
  line: number;
}

type ReaderViewMode = "raw" | "preview" | "split" | "source";

const PAGE_HEADING_RE = /^##\s+第\s*(\d+)\s*页\s*$/;
const PAGE_TITLE_ONLY_RE = /^第\s*\d+\s*页$/;
const PAGE_PREFIX_RE = /^第\s*\d+\s*页\s*>\s*/;
const PAGE_LABEL_RE = /第\s*(\d+)\s*页/;
const CHUNK_SUFFIX_RE = /\s*\(\d+\/\d+\)$/;

function inferPageNoAtLine(lines: string[], targetLine: number, fallbackHeading?: string): number {
  if (lines.length > 0 && targetLine > 0) {
    const startIdx = Math.min(lines.length - 1, Math.max(0, targetLine - 1));
    for (let i = startIdx; i >= 0; i--) {
      const m = PAGE_HEADING_RE.exec(lines[i].trim());
      if (m) {
        const n = Number.parseInt(m[1], 10);
        if (Number.isFinite(n) && n >= 1) return n;
      }
    }
  }
  if (fallbackHeading) {
    const m = PAGE_LABEL_RE.exec(fallbackHeading);
    if (m) {
      const n = Number.parseInt(m[1], 10);
      if (Number.isFinite(n) && n >= 1) return n;
    }
  }
  return 1;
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

export function SectionReaderDrawer({
  target,
  onClose,
  onDocReparsed,
}: SectionReaderDrawerProps) {
  const { locale, t } = useI18n();
  const { toast } = useToast();
  const [doc, setDoc] = useState<DocumentItem | null>(null);
  const [loading, setLoading] = useState(false);
  const [reparsing, setReparsing] = useState(false);
  const [error, setError] = useState("");
  const [viewMode, setViewMode] = useState<ReaderViewMode>("preview");
  const [moreMenuOpen, setMoreMenuOpen] = useState(false);
  const [tocOpen, setTocOpen] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [copied, setCopied] = useState(false);
  const [assetVersion, setAssetVersion] = useState<number>(() => Date.now());

  // Auth-aware Blob URL state for inline PDF native preview
  const [rawBlobUrl, setRawBlobUrl] = useState<string>("");
  const [rawLoading, setRawLoading] = useState(false);
  const [rawError, setRawError] = useState("");
  const [rawReloadTick, setRawReloadTick] = useState(0);
  const [manualPdfPage, setManualPdfPage] = useState<number | null>(null);
  const loadedRawKeyRef = useRef<string>("");
  const latestBlobUrlRef = useRef<string>("");

  const moreMenuRef = useRef<HTMLDivElement>(null);
  const highlightRef = useRef<HTMLDivElement>(null);
  const sourceLineRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  const isPDF =
    doc?.file_type === "pdf" || target?.docTitle.toLowerCase().endsWith(".pdf") === true;
  const hasAnchor = Boolean(
    target &&
      (target.marker ||
        (target.startLine && target.startLine > 0) ||
        (target.sectionNo && target.sectionNo > 0))
  );
  const targetDocKey = target ? `${target.kbId}:${target.docId}` : "";

  const loadDocument = useCallback(async () => {
    if (!target) return;
    setLoading(true);
    setError("");
    try {
      const fullDoc = await api.getDoc(target.kbId, target.docId);
      setDoc(fullDoc);
      setAssetVersion(Date.now());
    } catch (err) {
      setError(err instanceof Error ? err.message : t.loadDocFailed);
    } finally {
      setLoading(false);
    }
  }, [target, t.loadDocFailed]);

  useEffect(() => {
    if (!target) {
      setDoc(null);
      setManualPdfPage(null);
      return;
    }
    const targetIsPDF = target.docTitle.toLowerCase().endsWith(".pdf");
    const anchored = Boolean(
      target.marker ||
        (target.startLine && target.startLine > 0) ||
        (target.sectionNo && target.sectionNo > 0)
    );
    // Direct PDF click opens native PDF viewer; AI citation anchor opens highlighted parsed view.
    setViewMode(targetIsPDF && !anchored ? "raw" : "preview");
    setManualPdfPage(null);
    setMoreMenuOpen(false);
    void loadDocument();
  }, [target, loadDocument]);

  // If doc metadata reveals it's a PDF (even if title lacked .pdf suffix) without an anchor, default to raw.
  useEffect(() => {
    if (!target || !doc) return;
    if (doc.file_type === "pdf" && !hasAnchor && !target.docTitle.toLowerCase().endsWith(".pdf")) {
      setViewMode((prev) => (prev === "preview" ? "raw" : prev));
    }
  }, [target, doc, hasAnchor]);

  // Exiting fullscreen while in split view gracefully falls back to parsed view.
  useEffect(() => {
    if (!expanded && viewMode === "split") {
      setViewMode("preview");
    }
  }, [expanded, viewMode]);

  // Fetch authenticated raw PDF Blob only when needed, and always revoke ObjectURL on change/close.
  const needsRawPDF = Boolean(target && isPDF && (viewMode === "raw" || viewMode === "split"));
  useEffect(() => {
    if (!target || !needsRawPDF) return;
    const fetchKey = `${targetDocKey}#${rawReloadTick}`;
    if (loadedRawKeyRef.current === fetchKey && latestBlobUrlRef.current) return;

    const controller = new AbortController();
    setRawLoading(true);
    setRawError("");

    void api
      .fetchDocRawBlob(target.kbId, target.docId, controller.signal)
      .then((blob) => {
        if (controller.signal.aborted) return;
        const pdfBlob =
          blob.type === "application/pdf" ? blob : new Blob([blob], { type: "application/pdf" });
        const createdUrl = URL.createObjectURL(pdfBlob);
        if (latestBlobUrlRef.current) {
          URL.revokeObjectURL(latestBlobUrlRef.current);
        }
        latestBlobUrlRef.current = createdUrl;
        loadedRawKeyRef.current = fetchKey;
        setRawBlobUrl(createdUrl);
      })
      .catch((err) => {
        if (controller.signal.aborted) return;
        setRawError(
          err instanceof Error
            ? err.message
            : locale === "zh"
              ? "加载 PDF 原件失败"
              : "Failed to load raw PDF"
        );
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setRawLoading(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [target, targetDocKey, needsRawPDF, rawReloadTick, locale]);

  // Release Blob URL whenever drawer closes or switches to a different document.
  useEffect(() => {
    return () => {
      if (latestBlobUrlRef.current) {
        URL.revokeObjectURL(latestBlobUrlRef.current);
        latestBlobUrlRef.current = "";
      }
      loadedRawKeyRef.current = "";
      setRawBlobUrl("");
      setRawError("");
      setRawReloadTick(0);
    };
  }, [targetDocKey]);

  // While a PDF is parsing/re-parsing, keep the user on the original PDF view and lock
  // Parsed / Split views until parsing completes so stale or incomplete content is never shown.
  const isDocInFlight = doc?.parse_status === "pending" || doc?.parse_status === "parsing";
  useEffect(() => {
    if (isPDF && (reparsing || isDocInFlight) && viewMode !== "raw") {
      setViewMode("raw");
    }
  }, [isPDF, reparsing, isDocInFlight, viewMode]);

  // If the currently viewed document is still parsing in background, silently refresh every 1s until done.
  // Keep previous content_md visible during re-parse so the reading area never flashes blank.
  useEffect(() => {
    if (!target || !isDocInFlight) return;
    const timer = window.setInterval(() => {
      void api
        .getDoc(target.kbId, target.docId)
        .then((latest) => {
          const latestInFlight =
            latest.parse_status === "pending" || latest.parse_status === "parsing";
          setDoc((prev) => {
            if (latestInFlight && !latest.content_md && prev?.content_md) {
              return {
                ...latest,
                content_md: prev.content_md,
                outline: latest.outline?.length ? latest.outline : prev.outline,
                section_count: latest.section_count || prev.section_count,
                char_count: latest.char_count || prev.char_count,
              };
            }
            return latest;
          });
          if (latest.parse_status === "ready" || latest.parse_status === "failed") {
            setAssetVersion(Date.now());
            onDocReparsed?.();
          }
        })
        .catch(() => {
          // ignore transient poll errors
        });
    }, 1000);
    return () => window.clearInterval(timer);
  }, [target, isDocInFlight, onDocReparsed]);

  useEffect(() => {
    if (!target) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (moreMenuOpen) setMoreMenuOpen(false);
        else onClose();
      }
    };
    const onDown = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setMoreMenuOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onDown);
    };
  }, [target, moreMenuOpen, onClose]);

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

  const fullMD = doc?.content_md ?? "";
  const allLines = useMemo(() => (fullMD ? fullMD.split("\n") : []), [fullMD]);
  const isPlainText =
    doc?.file_type === "txt" || target?.docTitle.toLowerCase().endsWith(".txt") === true;

  const inferredPdfPage = useMemo(() => {
    if (!isPDF || !highlightRange) return 1;
    const outlineHeading = highlightRange.sectionNo
      ? doc?.outline?.find((o) => o.section_no === highlightRange.sectionNo)?.heading
      : undefined;
    return inferPageNoAtLine(allLines, highlightRange.start, outlineHeading);
  }, [isPDF, highlightRange, allLines, doc?.outline]);

  const activePdfPage = manualPdfPage ?? inferredPdfPage;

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
  const tocItems = useMemo(() => {
    if (!fullMD) return [];
    const mdHeadings = isPlainText ? [] : extractTocHeadings(fullMD, headingPrefix);
    const nonPageMdHeadings = mdHeadings.filter(
      (h) => !PAGE_HEADING_RE.test(`## ${h.text}`) && !PAGE_TITLE_ONLY_RE.test(h.text)
    );

    // Prefer backend doc.outline so the TOC count & items stay consistent with stored sections
    // (avoiding heading-only cover shells or synthetic page dividers).
    if (doc?.outline && doc.outline.length > 0) {
      const normalized = doc.outline
        .map((item) => {
          const cleaned = item.heading.trim().replace(PAGE_PREFIX_RE, "").trim();
          const isPage = PAGE_TITLE_ONLY_RE.test(cleaned);
          return { item, cleaned, isPage };
        })
        .filter((entry) => entry.cleaned !== "");

      const hasSemantic = normalized.some((e) => !e.isPage && e.cleaned !== "正文");
      const filtered = hasSemantic ? normalized.filter((e) => !e.isPage) : normalized;

      const items = filtered.map(({ item, cleaned }) => {
        const segments = cleaned.split(" > ").map((s) => s.trim()).filter(Boolean);
        const displayText = segments.length > 0 ? segments[segments.length - 1] : cleaned;
        const isContinuationChunk = /\(\d+\/\d+\)$/.test(displayText) && !/\(1\/\d+\)$/.test(displayText);
        const matchKey = displayText.replace(CHUNK_SUFFIX_RE, "").trim();

        // Bind to the exact rendered Markdown heading ID when available so clicking jumps cleanly.
        const matchedHeading = isContinuationChunk
          ? undefined
          : mdHeadings.find(
              (h) =>
                h.line >= item.start_line &&
                h.line <= item.end_line &&
                h.text.trim() === matchKey
            ) ??
            nonPageMdHeadings.find((h) => h.line === item.start_line) ??
            mdHeadings.find((h) => h.line === item.start_line) ??
            nonPageMdHeadings.find((h) => h.text.trim() === matchKey);

        return {
          id: matchedHeading?.id ?? `${headingPrefix}-sec-${item.section_no}`,
          level: Math.max(1, Math.min(4, item.level || matchedHeading?.level || 1)),
          text: displayText,
          fullText: cleaned,
          line: matchedHeading?.line ?? item.start_line,
        };
      });

      if (items.length > 1) return items;
    }

    // Fallback to extracted Markdown headings, filtering out "## 第 N 页" whenever semantic
    // headings exist (only keeping page numbers for headingless / pure scanned docs).
    if (nonPageMdHeadings.length > 0) {
      return nonPageMdHeadings;
    }
    return mdHeadings;
  }, [fullMD, headingPrefix, isPlainText, doc?.outline]);

  const tocMinLevel = useMemo(
    () => (tocItems.length > 0 ? Math.min(...tocItems.map((i) => i.level)) : 1),
    [tocItems]
  );

  useEffect(() => {
    if (loading || !highlightRange || viewMode === "raw") return;
    const timer = window.setTimeout(() => {
      const el = viewMode === "source" ? sourceLineRef.current : highlightRef.current;
      el?.scrollIntoView({ behavior: "smooth", block: "center" });
    }, 80);
    return () => window.clearTimeout(timer);
  }, [loading, highlightRange, viewMode]);

  if (!target) return null;

  const docName = doc?.title || target.docTitle;
  const fullPathTitle = target.kbName ? `${target.kbName} / ${docName}` : docName;

  const handleCopyAll = () => {
    if (!fullMD) return;
    void navigator.clipboard?.writeText(fullMD);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1600);
  };

  const handleDownloadMD = () => {
    if (!fullMD) return;
    const base = docName.replace(/[/\\?%*:|"<>]/g, "_");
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

  const handleReparse = async () => {
    if (!target || reparsing) return;
    setReparsing(true);
    setError("");
    if (isPDF && viewMode !== "raw") {
      setViewMode("raw");
    }
    const parseKey = `parse:${target.docId}`;
    try {
      const res = await api.reparseDoc(target.kbId, target.docId);
      setDoc((prev) => {
        if (res.meta.queued && !res.data.content_md && prev?.content_md) {
          return {
            ...res.data,
            content_md: prev.content_md,
            outline: res.data.outline?.length ? res.data.outline : prev.outline,
            section_count: res.data.section_count || prev.section_count,
            char_count: res.data.char_count || prev.char_count,
          };
        }
        return res.data;
      });
      if (!res.meta.queued) {
        setAssetVersion(Date.now());
      }
      onDocReparsed?.();
      if (res.meta.queued) {
        toast(locale === "zh" ? "正在后台解析…" : "Parsing in background…", "info", {
          key: parseKey,
        });
        return;
      }
      toast(
        locale === "zh" ? `解析完成 · ${docName}` : `Parsed · ${docName}`,
        "success",
        { key: parseKey }
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : t.loadDocFailed, "error", { key: parseKey });
    } finally {
      setReparsing(false);
    }
  };

  const jumpToHeading = (item: TocHeading) => {
    if (isPDF) {
      const page = inferPageNoAtLine(allLines, item.line, item.text);
      setManualPdfPage(page);
    }
    if (viewMode === "source" || isPlainText) {
      const el =
        scrollRef.current?.querySelector(`[data-source-line="${item.line}"]`) ??
        scrollRef.current?.querySelector(`[data-text-line="${item.line}"]`);
      el?.scrollIntoView({ behavior: "smooth", block: "start" });
      return;
    }
    const el = document.getElementById(item.id);
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
      return;
    }
    const fallbackEl = scrollRef.current?.querySelector(`[data-text-line="${item.line}"]`);
    fallbackEl?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  const renderRawPDFPane = () => {
    if (rawLoading && !rawBlobUrl) {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-2.5 bg-subtle/30 text-xs text-ink-muted dark:bg-[#141416]">
          <Loader2 className="h-5 w-5 animate-spin text-accent" />
          <span>{locale === "zh" ? "正在加载 PDF 原件..." : "Loading original PDF..."}</span>
        </div>
      );
    }
    if (rawError) {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
          <div className="max-w-md rounded-xl border border-conflict-border bg-conflict-soft px-4 py-3 text-xs text-conflict">
            {rawError}
          </div>
          <button
            type="button"
            onClick={() => setRawReloadTick((n) => n + 1)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-surface px-3 py-1.5 text-xs font-medium text-ink-secondary hover:text-ink"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{locale === "zh" ? "重新加载原件" : "Retry loading PDF"}</span>
          </button>
        </div>
      );
    }
    if (!rawBlobUrl) return null;
    const iframeSrc = `${rawBlobUrl}#page=${activePdfPage}`;
    return (
      <iframe
        key={iframeSrc}
        src={iframeSrc}
        title={docName}
        className="h-full w-full border-0 bg-[#525659]"
      />
    );
  };

  const renderParsedPane = () => (
    <div ref={scrollRef} className="scrollbar-thin h-full flex-1 overflow-y-auto bg-surface">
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
      ) : isDocInFlight && !fullMD ? (
        <div className="flex flex-col items-center justify-center gap-3 py-24 text-center">
          <Loader2 className="h-5 w-5 animate-spin text-accent" />
          <div className="text-xs font-medium text-ink">
            {doc?.parse_progress ||
              (locale === "zh" ? "正在后台解析文档..." : "Parsing document in background...")}
          </div>
        </div>
      ) : doc?.parse_status === "failed" ? (
        <div className="mx-auto max-w-[780px] px-7 py-10 md:px-12">
          <div className="flex items-start justify-between gap-3 rounded-xl border border-conflict-border bg-conflict-soft p-4 text-xs text-conflict">
            <div className="leading-relaxed">
              {doc.parse_error || (locale === "zh" ? "文档解析失败" : "Document parse failed")}
            </div>
            <button
              type="button"
              disabled={reparsing}
              onClick={() => void handleReparse()}
              className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-conflict-border bg-surface px-2.5 py-1 text-[11.5px] font-medium text-conflict hover:bg-conflict-soft disabled:opacity-40"
            >
              <RotateCcw className={`h-3 w-3 ${reparsing ? "animate-spin" : ""}`} />
              <span>{locale === "zh" ? "重试" : "Retry"}</span>
            </button>
          </div>
        </div>
      ) : !fullMD ? (
        <div className="py-20 text-center text-xs text-ink-muted">{t.emptyDocContent}</div>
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
              const isFirstHighlight = highlightRange !== null && lineNo === highlightRange.start;
              return (
                <div
                  key={lineNo}
                  ref={isFirstHighlight ? sourceLineRef : undefined}
                  data-source-line={lineNo}
                  className={["flex px-3", inHighlight ? "highlight-quote" : ""].join(" ")}
                >
                  <span className="w-11 shrink-0 select-none pr-4 text-right text-[11.5px] text-ink-muted/80">
                    {lineNo}
                  </span>
                  <span className="whitespace-pre-wrap break-words text-ink">{line || " "}</span>
                </div>
              );
            })}
          </div>
        </div>
      ) : isPlainText ? (
        /* Clean Plain-Text Reading View (preserves indentation, TOCs, and numbered headings verbatim) */
        <article className="mx-auto max-w-[820px] px-6 py-8 md:px-12 md:py-10">
          <div className="font-mono text-[13.5px] leading-[1.78] text-[#1E293B] dark:text-[#D4D4D8]">
            {allLines.map((line, i) => {
              const lineNo = i + 1;
              const inHighlight =
                highlightRange !== null &&
                lineNo >= highlightRange.start &&
                lineNo <= highlightRange.end;
              const isFirstHighlight = highlightRange !== null && lineNo === highlightRange.start;
              return (
                <div
                  key={lineNo}
                  ref={isFirstHighlight ? highlightRef : undefined}
                  data-text-line={lineNo}
                  className={[
                    "whitespace-pre-wrap break-words",
                    inHighlight ? "highlight-quote -mx-3 px-3" : "",
                  ].join(" ")}
                >
                  {line || "\u00A0"}
                </div>
              );
            })}
          </div>

          {doc && (
            <footer className="mt-12 flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-4 text-[12px] text-ink-muted">
              <span className="font-mono">
                {t.docEndStats(doc.char_count.toLocaleString(), doc.section_count, allLines.length)}
              </span>
              <button
                type="button"
                onClick={() => scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" })}
                className="font-medium text-ink-secondary hover:text-accent"
              >
                {t.backToTop}
              </button>
            </footer>
          )}
        </article>
      ) : (
        /* Continuous Editorial Full-Document Preview */
        <article className="mx-auto max-w-[800px] px-6 py-8 md:px-10 md:py-9">
          {segments ? (
            <>
              {segments.before && (
                <MarkdownView
                  content={segments.before}
                  variant="document"
                  headingPrefix={headingPrefix}
                  assetVersion={assetVersion}
                />
              )}
              <div
                ref={highlightRef}
                className="highlight-quote my-5 -mx-4 rounded-r-xl px-4 py-3.5 transition"
              >
                <div className="mb-2 flex items-center gap-2 text-[11.5px] font-medium text-accent">
                  {highlightRange?.marker && (
                    <span className="sapphire-enamel rounded-[5px] px-1.5 py-0.5 font-mono text-[10.5px] leading-none">
                      {highlightRange.marker}
                    </span>
                  )}
                  <span className="font-mono text-[11.5px]">
                    {t.citationAnchorLabel}
                    {highlightRange?.sectionNo ? ` · §${highlightRange.sectionNo}` : ""}
                    {highlightRange ? ` · L${highlightRange.start}–L${highlightRange.end}` : ""}
                  </span>
                </div>
                <MarkdownView
                  content={segments.focus}
                  variant="document"
                  headingPrefix={headingPrefix}
                  assetVersion={assetVersion}
                />
              </div>
              {segments.after && (
                <MarkdownView
                  content={segments.after}
                  variant="document"
                  headingPrefix={headingPrefix}
                  assetVersion={assetVersion}
                />
              )}
            </>
          ) : (
            <MarkdownView
              content={fullMD}
              variant="document"
              headingPrefix={headingPrefix}
              assetVersion={assetVersion}
            />
          )}

          {doc && (
            <footer className="mt-12 flex flex-wrap items-center justify-between gap-2 border-t border-line/70 pt-4 text-[12px] text-ink-muted">
              <span className="font-mono">
                {t.docEndStats(doc.char_count.toLocaleString(), doc.section_count, allLines.length)}
              </span>
              <button
                type="button"
                onClick={() => scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" })}
                className="font-medium text-ink-secondary hover:text-accent"
              >
                {t.backToTop}
              </button>
            </footer>
          )}
        </article>
      )}
    </div>
  );

  const showTocButton = tocItems.length > 1 && viewMode !== "raw";
  const showProgressPill = reparsing || isDocInFlight;
  const parsedTabLocked = isPDF && showProgressPill;
  const parsedLockTip =
    locale === "zh" ? "正在解析中，解析完成后可查看" : "Parsing in progress; available once ready";
  const reparseProgress = formatParseProgress(
    isDocInFlight ? doc?.parse_status : "pending",
    doc?.parse_progress,
    locale
  );

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end bg-slate-900/15 backdrop-blur-[2px] dark:bg-black/45"
      onClick={onClose}
    >
      <aside
        className={[
          "flex h-full w-full flex-col border-l border-[#DCE3EE] bg-surface shadow-[-12px_0_36px_rgba(15,23,42,0.08),-2px_0_8px_rgba(15,23,42,0.03)] transition-[max-width] duration-200 dark:border-white/[0.08] dark:bg-[#141416] dark:shadow-[-16px_0_44px_rgba(0,0,0,0.6)]",
          expanded ? "max-w-[100vw]" : "max-w-[900px]",
        ].join(" ")}
        onClick={(e) => e.stopPropagation()}
      >
        {/* 48px Ceramic Glass Top Bar */}
        <header className="sticky top-0 z-20 flex h-12 shrink-0 items-center justify-between gap-3 border-b border-line/70 bg-[#F8FAFD]/85 px-5 backdrop-blur-md dark:border-white/[0.08] dark:bg-[#141416]/85">
          {/* Left Breadcrumb */}
          <div className="flex min-w-0 items-center gap-1.5 text-[13px]" title={fullPathTitle}>
            {target.kbName && (
              <>
                <span className="hidden max-w-[200px] shrink-0 truncate text-[#94A3B8] dark:text-ink-muted sm:inline">
                  {target.kbName}
                </span>
                <span className="hidden select-none text-[#CBD5E1] dark:text-white/20 sm:inline">
                  /
                </span>
              </>
            )}
            <span className="min-w-0 truncate font-medium text-[#0F172A] dark:text-ink">
              {docName}
            </span>
            {highlightRange?.marker && (
              <span className="sapphire-enamel ml-1 shrink-0 rounded-[5px] px-1.5 py-0.5 font-mono text-[10.5px] font-medium leading-none">
                {highlightRange.marker} · L{highlightRange.start}–L{highlightRange.end}
              </span>
            )}
          </div>

          {/* Right Controls */}
          <div className="flex shrink-0 items-center gap-1.5">
            {/* Segmented Mode Pill: PDF -> 原件 | 解析 (| 对照 in fullscreen), Others -> 阅读 | 原文 */}
            <div
              className="recessed-track inline-flex items-center gap-0.5 rounded-[9px] p-[2px]"
              role="tablist"
              aria-label={t.viewModeMenuTip}
            >
              {isPDF ? (
                <>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={viewMode === "raw"}
                    onClick={() => setViewMode("raw")}
                    className={[
                      "rounded-[7px] px-2.5 py-1 text-[12px] font-medium leading-none transition",
                      viewMode === "raw"
                        ? "mode-tab-active"
                        : "text-ink-secondary hover:text-ink",
                    ].join(" ")}
                  >
                    {locale === "zh" ? "原件" : "Original"}
                  </button>
                  <button
                    type="button"
                    role="tab"
                    disabled={parsedTabLocked}
                    aria-selected={viewMode === "preview"}
                    aria-disabled={parsedTabLocked}
                    title={parsedTabLocked ? parsedLockTip : undefined}
                    onClick={() => {
                      if (!parsedTabLocked) setViewMode("preview");
                    }}
                    className={[
                      "rounded-[7px] px-2.5 py-1 text-[12px] font-medium leading-none transition",
                      parsedTabLocked
                        ? "cursor-not-allowed text-ink-muted/50 opacity-50"
                        : viewMode === "preview"
                          ? "mode-tab-active"
                          : "text-ink-secondary hover:text-ink",
                    ].join(" ")}
                  >
                    {locale === "zh" ? "解析" : "Parsed"}
                  </button>
                  {expanded && (
                    <button
                      type="button"
                      role="tab"
                      disabled={parsedTabLocked}
                      aria-selected={viewMode === "split"}
                      aria-disabled={parsedTabLocked}
                      title={parsedTabLocked ? parsedLockTip : undefined}
                      onClick={() => {
                        if (!parsedTabLocked) setViewMode("split");
                      }}
                      className={[
                        "rounded-[7px] px-2.5 py-1 text-[12px] font-medium leading-none transition",
                        parsedTabLocked
                          ? "cursor-not-allowed text-ink-muted/50 opacity-50"
                          : viewMode === "split"
                            ? "mode-tab-active"
                            : "text-ink-secondary hover:text-ink",
                      ].join(" ")}
                    >
                      {locale === "zh" ? "对照" : "Split"}
                    </button>
                  )}
                </>
              ) : (
                <>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={viewMode === "preview"}
                    onClick={() => setViewMode("preview")}
                    className={[
                      "rounded-[7px] px-2.5 py-1 text-[12px] font-medium leading-none transition",
                      viewMode === "preview"
                        ? "mode-tab-active"
                        : "text-ink-secondary hover:text-ink",
                    ].join(" ")}
                  >
                    {t.readerModeRead}
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={viewMode === "source"}
                    onClick={() => setViewMode("source")}
                    className={[
                      "rounded-[7px] px-2.5 py-1 text-[12px] font-medium leading-none transition",
                      viewMode === "source"
                        ? "mode-tab-active"
                        : "text-ink-secondary hover:text-ink",
                    ].join(" ")}
                  >
                    {t.readerModeSource}
                  </button>
                </>
              )}
            </div>

            <span className="mx-0.5 h-4 w-px bg-line/90 dark:bg-white/[0.08]" aria-hidden="true" />

            {/* Borderless Ghost Icon Group */}
            <div className="flex items-center gap-0.5">
              {showProgressPill ? (
                <div
                  role="progressbar"
                  aria-valuenow={reparseProgress.percent}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-label={doc?.parse_progress || reparseProgress.shortLabel}
                  title={doc?.parse_progress || reparseProgress.shortLabel}
                  className="relative inline-flex h-7 shrink-0 items-center gap-1.5 overflow-hidden rounded-[8px] border border-[#DCE3EE] bg-[#F4F7FC] px-2.5 text-[11.5px] font-medium text-[#1E293B] select-none dark:border-white/[0.10] dark:bg-white/[0.06] dark:text-zinc-200"
                >
                  <Loader2 className="h-3 w-3 shrink-0 animate-spin text-[#284CB0] dark:text-[#60A5FA]" />
                  <span className="max-w-[92px] truncate leading-none">
                    {reparseProgress.stageLabel}
                  </span>
                  <span className="shrink-0 font-mono text-[11px] tabular-nums leading-none text-[#284CB0] dark:text-zinc-400">
                    {reparseProgress.percent}%
                  </span>
                  <span
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-x-0 bottom-0 h-[2.5px] bg-slate-200/80 dark:bg-white/[0.08]"
                  >
                    <span
                      className={[
                        "block h-full bg-[#284CB0] transition-[width] duration-300 ease-out dark:bg-[#60A5FA]",
                        reparseProgress.indeterminate ? "animate-pulse" : "",
                      ].join(" ")}
                      style={{ width: `${reparseProgress.percent}%` }}
                    />
                  </span>
                </div>
              ) : (
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void handleReparse()}
                  className="inline-flex h-7 items-center gap-1 rounded-lg px-2 text-[12px] font-medium text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink disabled:opacity-45 dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                  title={
                    locale === "zh"
                      ? "从原始文件重新解析当前文档与章节"
                      : "Re-parse document from original file"
                  }
                  aria-label={locale === "zh" ? "重新解析" : "Re-parse"}
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">
                    {locale === "zh" ? "重新解析" : "Re-parse"}
                  </span>
                </button>
              )}

              {showTocButton && (
                <button
                  type="button"
                  onClick={() => setTocOpen((v) => !v)}
                  className={[
                    "rounded-lg p-1.5 transition",
                    tocOpen
                      ? "bg-accent-soft text-accent"
                      : "text-[#475569] hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink",
                  ].join(" ")}
                  title={t.tocToggleTip}
                  aria-label={t.tocNavAria}
                >
                  <ListTree className="h-4 w-4" />
                </button>
              )}

              <button
                type="button"
                onClick={() => setExpanded((v) => !v)}
                className="rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                title={expanded ? t.restoreReaderTip : t.expandReaderTip}
                aria-label={expanded ? t.restoreReaderTip : t.expandReaderTip}
              >
                {expanded ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
              </button>

              {/* ··· Overflow Menu */}
              <div ref={moreMenuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setMoreMenuOpen((v) => !v)}
                  className={[
                    "rounded-lg p-1.5 transition",
                    moreMenuOpen
                      ? "bg-ink/[0.06] text-ink dark:bg-white/[0.08]"
                      : "text-[#475569] hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink",
                  ].join(" ")}
                  title={t.moreActionsTip}
                  aria-label={t.moreActionsTip}
                >
                  <MoreHorizontal className="h-4 w-4" />
                </button>

                {moreMenuOpen && (
                  <div className="animate-pop-in ceramic-card absolute right-0 top-full z-40 mt-1.5 w-48 rounded-xl p-1.5 text-[12.5px]">
                    {isPDF && (
                      <button
                        type="button"
                        disabled={parsedTabLocked}
                        title={parsedTabLocked ? parsedLockTip : undefined}
                        onClick={() => {
                          if (parsedTabLocked) return;
                          setViewMode((prev) => (prev === "source" ? "preview" : "source"));
                          setMoreMenuOpen(false);
                        }}
                        className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink disabled:cursor-not-allowed disabled:opacity-45 dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                      >
                        <Code2 className="h-3.5 w-3.5" />
                        <span>
                          {viewMode === "source"
                            ? locale === "zh"
                              ? "切回解析视图"
                              : "Back to Parsed"
                            : locale === "zh"
                              ? "查看 Markdown 源码"
                              : "Markdown Source"}
                        </span>
                      </button>
                    )}

                    <button
                      type="button"
                      disabled={loading}
                      onClick={() => {
                        setMoreMenuOpen(false);
                        void loadDocument();
                      }}
                      className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink disabled:opacity-40 dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                    >
                      <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
                      <span>{t.refreshDocTip}</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => {
                        handleCopyAll();
                        setMoreMenuOpen(false);
                      }}
                      className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                    >
                      {copied ? (
                        <Check className="h-3.5 w-3.5 text-aligned" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>{copied ? t.copiedFullMD : t.copyFullMD}</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => {
                        handleDownloadMD();
                        setMoreMenuOpen(false);
                      }}
                      className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                    >
                      <Download className="h-3.5 w-3.5" />
                      <span>{t.downloadMD}</span>
                    </button>
                  </div>
                )}
              </div>

              <button
                type="button"
                onClick={onClose}
                className="rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                title={t.closeReaderTip}
                aria-label={t.closeReaderTip}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>
        </header>

        {/* Main Reader Body */}
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {showTocButton && tocOpen && (
            <nav
              className="scrollbar-thin hidden w-60 shrink-0 overflow-y-auto border-r border-line/70 bg-[#F8FAFD]/70 px-3 py-5 dark:border-white/[0.08] dark:bg-[#18181B] sm:block"
              aria-label={t.tocNavAria}
            >
              <div className="mb-2.5 px-2 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                {t.tocHeader(tocItems.length)}
              </div>
              <div className="space-y-0.5">
                {tocItems.map((item, idx) => (
                  <button
                    key={`${item.id}-${item.line}-${idx}`}
                    type="button"
                    onClick={() => jumpToHeading(item)}
                    style={{ paddingLeft: `${Math.max(0, item.level - tocMinLevel) * 12 + 8}px` }}
                    className="block w-full truncate rounded-lg py-1.5 pr-2 text-left text-[12.5px] text-ink-secondary transition hover:bg-ink/[0.045] hover:text-accent dark:hover:bg-white/[0.06] dark:hover:text-ink"
                    title={item.fullText ?? item.text}
                  >
                    {item.text}
                  </button>
                ))}
              </div>
            </nav>
          )}

          {isPDF && viewMode === "raw" ? (
            <div className="h-full min-h-0 flex-1">{renderRawPDFPane()}</div>
          ) : isPDF && viewMode === "split" && expanded ? (
            <div className="grid h-full min-h-0 flex-1 grid-cols-1 lg:grid-cols-2">
              <div className="h-full min-h-0 border-r border-line/80 dark:border-white/[0.08]">
                {renderRawPDFPane()}
              </div>
              <div className="h-full min-h-0 overflow-hidden">{renderParsedPane()}</div>
            </div>
          ) : (
            renderParsedPane()
          )}
        </div>
      </aside>
    </div>
  );
}
