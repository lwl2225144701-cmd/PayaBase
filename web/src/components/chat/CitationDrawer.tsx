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
    <aside className="flex w-80 shrink-0 flex-col border-l border-slate-200/80 bg-white/95 lg:w-96">
      <div className="flex items-center justify-between border-b border-slate-200/80 px-4 py-3">
        <div className="flex min-w-0 items-center gap-2">
          <span className="rounded bg-indigo-600 px-1.5 py-0.5 font-mono text-xs font-semibold text-white">
            {citation.marker}
          </span>
          <span className="truncate text-sm font-semibold text-slate-900">原文依据核验</span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="rounded-md p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
          aria-label="关闭引用详情"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div className="border-b border-slate-100 bg-slate-50/70 px-4 py-3 text-xs">
        <div className="flex items-center gap-1.5 font-medium text-slate-900">
          <BookOpen className="h-3.5 w-3.5 shrink-0 text-indigo-600" />
          <span className="truncate">{citation.doc_title}</span>
        </div>
        <div className="mt-1 text-slate-500">
          章节：{citation.heading || "正文"} · 第 {citation.section_no} 节（行 {citation.start_line}–
          {citation.end_line}）
        </div>
        {kbId && (
          <Link
            to={`/kb/${kbId}?doc=${encodeURIComponent(citation.doc_id)}&section=${citation.section_no}`}
            className="mt-2 inline-flex items-center gap-1 font-medium text-indigo-600 hover:text-indigo-800"
          >
            <span>在知识库中查看全文</span>
            <ExternalLink className="h-3 w-3" />
          </Link>
        )}
      </div>

      <div className="scrollbar-thin flex-1 overflow-y-auto p-4">
        {loading ? (
          <div className="flex items-center justify-center gap-2 py-12 text-xs text-slate-400">
            <Loader2 className="h-4 w-4 animate-spin" />
            <span>正在加载完整章节原文...</span>
          </div>
        ) : section ? (
          <MarkdownView content={section.content} />
        ) : (
          <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs leading-relaxed text-slate-700">
            {citation.snippet}
          </div>
        )}
      </div>
    </aside>
  );
}
