import { useState } from "react";
import { ChevronDown, ChevronRight, FileSearch, Loader2, Zap } from "lucide-react";
import type { ToolTraceItem } from "@/types";

interface ToolTraceCardProps {
  traces: ToolTraceItem[];
  activeTool?: { tool: string; args: string } | null;
  fastPath?: boolean;
}

const TOOL_LABELS: Record<string, string> = {
  list_documents: "查看目录",
  search_kb: "全文检索",
  read_section: "精读章节",
  read_document: "精读全文",
};

export function ToolTraceCard({ traces, activeTool, fastPath }: ToolTraceCardProps) {
  const [open, setOpen] = useState(false);

  if (!activeTool && traces.length === 0 && !fastPath) {
    return null;
  }

  if (!activeTool && traces.length === 0 && fastPath) {
    return (
      <div className="mb-2.5 inline-flex items-center gap-1.5 rounded-full border border-ok-border bg-ok-soft px-2.5 py-0.5 text-[11px] font-medium text-ok">
        <Zap className="h-3 w-3" />
        <span>Fast Path · 小库全文直注（零工具往返）</span>
      </div>
    );
  }

  const totalMS = traces.reduce((acc, item) => acc + (item.duration_ms || 0), 0);

  return (
    <div className="mb-3 rounded-xl border border-line bg-subtle/60 text-xs">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-ink-secondary transition hover:text-ink"
      >
        <div className="flex min-w-0 items-center gap-2">
          {activeTool ? (
            <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" />
          ) : (
            <FileSearch className="h-3.5 w-3.5 shrink-0 text-accent" />
          )}
          <span className="truncate font-medium">
            {activeTool
              ? `正在${TOOL_LABELS[activeTool.tool] ?? activeTool.tool}...`
              : `已翻阅知识库 ${traces.length} 步（检索总耗时 ${totalMS} ms）`}
          </span>
        </div>
        {open ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        )}
      </button>

      {open && (
        <div className="space-y-1.5 border-t border-line/80 px-3 py-2.5">
          {traces.map((t, idx) => (
            <div
              key={`${t.tool}-${idx}`}
              className="flex items-start justify-between gap-2 text-[12px]"
            >
              <div className="min-w-0 flex-1">
                <span className="mr-1.5 rounded bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] font-medium text-accent">
                  {TOOL_LABELS[t.tool] ?? t.tool}
                </span>
                <span className="text-ink-secondary">{t.summary}</span>
              </div>
              <span className="shrink-0 font-mono text-[11px] text-ink-muted">
                {t.duration_ms}ms
              </span>
            </div>
          ))}
          {activeTool && (
            <div className="flex items-center gap-2 text-[12px] text-accent">
              <Loader2 className="h-3 w-3 animate-spin" />
              <span className="font-mono">{activeTool.tool}</span>
              {activeTool.args && (
                <span className="truncate text-ink-muted">{activeTool.args}</span>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
