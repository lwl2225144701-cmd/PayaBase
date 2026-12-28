import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { BookOpen, ExternalLink, Loader2, X } from "lucide-react";
import { api } from "@/lib/api";
import type { Citation, DocSection } from "@/types";
import { MarkdownView } from "@/components/MarkdownView";

interface CitationDrawerProps {
  kbId: string;
  citation: Citation | null;
  onClose: () => void;
}

export function CitationDrawer({ kbId, citation, onClose }: CitationDrawerProps) {
  const [section, setSection] = useState<DocSection | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!citation || !kbId) {
      setSection(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    api
      .getDocSections(kbId, citation.doc_id, citation.section_no, 0)
      .then((list) => {
        if (!cancelled) {
          setSection(list[0] ?? null);
        }
      })
      .catch(() => {
        if (!cancelled) setSection(null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [kbId, citation]);

  if (!citation) return null;

  return (
    <aside className="flex w-80 shrink-0 flex-col border-l border-line bg-surface lg:w-96">
      <div className="flex items-center justify-between border-b border-line px-4 py-3.5">
        <div className="flex min-w-0 items-center gap-2">
          <span className="rounded-md bg-accent px-2 py-0.5 font-mono text-xs font-semibold text-accent-fg">
            {citation.marker}
          </span>
          <span className="truncate text-sm font-bold text-ink">原文依据核验</span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="rounded-lg p-1 text-ink-muted hover:bg-subtle hover:text-ink"
          aria-label="关闭引用详情"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div className="border-b border-line bg-subtle/40 px-4 py-3 text-xs">
        <div className="flex items-center gap-1.5 font-semibold text-ink">
          <BookOpen className="h-3.5 w-3.5 shrink-0 text-accent" />
          <span className="truncate">{citation.doc_title}</span>
        </div>
        <div className="mt-1 text-ink-muted">
          章节：{citation.heading || "正文"} · 第 {citation.section_no} 节（行 {citation.start_line}–
          {citation.end_line}）
        </div>
        {kbId && (
          <Link
            to={`/kb/${kbId}?doc=${encodeURIComponent(citation.doc_id)}&section=${citation.section_no}`}
            className="mt-2 inline-flex items-center gap-1 font-semibold text-accent hover:opacity-80"
          >
            <span>在知识库中展开全文阅读</span>
            <ExternalLink className="h-3 w-3" />
          </Link>
        )}
      </div>

      <div className="scrollbar-thin flex-1 overflow-y-auto bg-canvas/25 p-4">
        {loading ? (
          <div className="flex items-center justify-center gap-2 py-12 text-xs text-ink-muted">
            <Loader2 className="h-4 w-4 animate-spin text-accent" />
            <span>正在翻开对应章节...</span>
          </div>
        ) : section ? (
          <div className="rounded-xl border border-line bg-elevated p-4 shadow-card">
            <MarkdownView content={section.content} />
          </div>
        ) : (
          <div className="rounded-xl border border-line bg-elevated p-3.5 text-xs leading-relaxed text-ink-secondary">
            {citation.snippet}
          </div>
        )}
      </div>
    </aside>
  );
}
