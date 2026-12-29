import { useEffect, useState } from "react";
import { BookOpen, ChevronLeft, ChevronRight, FileText, Layers, X } from "lucide-react";
import { api } from "@/lib/api";
import type { DocSection } from "@/types";
import { MarkdownView } from "./MarkdownView";

export interface SectionReaderTarget {
  kbId: string;
  docId: string;
  docTitle: string;
  sectionNo: number;
  startLine?: number;
  endLine?: number;
  marker?: string;
}

interface SectionReaderDrawerProps {
  target: SectionReaderTarget | null;
  onClose: () => void;
}

export function SectionReaderDrawer({ target, onClose }: SectionReaderDrawerProps) {
  const [sectionNo, setSectionNo] = useState(1);
  const [showAll, setShowAll] = useState(false);
  const [sections, setSections] = useState<DocSection[]>([]);
  const [totalSections, setTotalSections] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!target) return;
    setSectionNo(Math.max(1, target.sectionNo || 1));
    setShowAll(false);
  }, [target]);

  useEffect(() => {
    if (!target) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [target, onClose]);

  useEffect(() => {
    if (!target) return;
    let cancelled = false;
    setLoading(true);
    setError("");

    const load = async () => {
      try {
        const [docMeta, secs] = await Promise.all([
          api.getDoc(target.kbId, target.docId).catch(() => null),
          showAll
            ? api.getDocSections(target.kbId, target.docId)
            : api.getDocSections(target.kbId, target.docId, sectionNo, 1),
        ]);
        if (cancelled) return;
        if (docMeta) setTotalSections(docMeta.section_count);
        setSections(secs);
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : "加载原文章节失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [target, sectionNo, showAll]);

  if (!target) return null;

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/25 backdrop-blur-[1px]" onClick={onClose}>
      <aside
        className="flex h-full w-full max-w-2xl flex-col border-l border-line bg-surface shadow-float"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-3 border-b border-line px-5 py-4">
          <div className="min-w-0 flex items-center gap-2.5">
            <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <FileText className="h-4 w-4" />
            </span>
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <h3 className="truncate text-[14.5px] font-semibold text-ink">{target.docTitle}</h3>
                {target.marker && (
                  <span className="shrink-0 rounded-md bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] font-semibold text-accent">
                    [{target.marker}]
                  </span>
                )}
              </div>
              <p className="text-[12px] text-ink-muted">
                {showAll
                  ? `完整文档 · 共 ${totalSections || sections.length} 节`
                  : `当前定位 §${sectionNo}${totalSections ? ` / ${totalSections}` : ""}（含前后相邻上下文）`}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink"
            aria-label="关闭原文侧览"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Navigation Toolbar */}
        <div className="flex items-center justify-between gap-2 border-b border-line bg-subtle/40 px-5 py-2 text-xs">
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={showAll || sectionNo <= 1}
              onClick={() => setSectionNo((n) => Math.max(1, n - 1))}
              className="inline-flex items-center gap-1 rounded-lg border border-line bg-surface px-2.5 py-1 text-ink-secondary transition hover:border-line-strong hover:text-ink disabled:opacity-40"
            >
              <ChevronLeft className="h-3.5 w-3.5" />
              <span>上一节</span>
            </button>
            <button
              type="button"
              disabled={showAll || (totalSections > 0 && sectionNo >= totalSections)}
              onClick={() => setSectionNo((n) => n + 1)}
              className="inline-flex items-center gap-1 rounded-lg border border-line bg-surface px-2.5 py-1 text-ink-secondary transition hover:border-line-strong hover:text-ink disabled:opacity-40"
            >
              <span>下一节</span>
              <ChevronRight className="h-3.5 w-3.5" />
            </button>
          </div>
          <button
            type="button"
            onClick={() => setShowAll((v) => !v)}
            className={[
              "inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 font-medium transition",
              showAll
                ? "border-accent-border bg-accent-soft text-accent"
                : "border-line bg-surface text-ink-secondary hover:text-ink",
            ].join(" ")}
          >
            {showAll ? <Layers className="h-3.5 w-3.5" /> : <BookOpen className="h-3.5 w-3.5" />}
            <span>{showAll ? "回到定位窗口" : "查看全文"}</span>
          </button>
        </div>

        {/* Section Contents */}
        <div className="scrollbar-thin flex-1 overflow-y-auto p-5 space-y-4">
          {loading ? (
            <div className="space-y-3">
              <div className="h-24 animate-pulse rounded-xl bg-subtle" />
              <div className="h-36 animate-pulse rounded-xl bg-subtle" />
            </div>
          ) : error ? (
            <div className="rounded-xl border border-conflict-border bg-conflict-soft p-4 text-xs text-conflict">
              {error}
            </div>
          ) : sections.length === 0 ? (
            <div className="py-12 text-center text-xs text-ink-muted">未找到章节内容</div>
          ) : (
            sections.map((sec) => {
              const isFocus = !showAll && sec.section_no === sectionNo;
              return (
                <article
                  key={sec.id}
                  className={[
                    "rounded-xl border p-4 transition",
                    isFocus
                      ? "border-accent-border bg-accent-soft/25 ring-1 ring-accent/20"
                      : "border-line bg-surface",
                  ].join(" ")}
                >
                  <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 border-b border-line/70 pb-2">
                    <div className="flex items-center gap-2 text-xs font-semibold text-ink">
                      <span
                        className={[
                          "rounded-md px-1.5 py-0.5 font-mono text-[11px]",
                          isFocus
                            ? "bg-accent text-accent-fg"
                            : "bg-subtle text-ink-secondary",
                        ].join(" ")}
                      >
                        §{sec.section_no}
                      </span>
                      <span>{sec.heading || "正文"}</span>
                    </div>
                    <span className="font-mono text-[11px] text-ink-muted">
                      L{sec.start_line}–{sec.end_line} · {sec.char_count} 字
                    </span>
                  </div>
                  <MarkdownView content={sec.content} />
                </article>
              );
            })
          )}
        </div>
      </aside>
    </div>
  );
}
