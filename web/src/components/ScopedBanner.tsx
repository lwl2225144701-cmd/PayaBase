import { useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  FileText,
  Loader2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Wrench,
} from "lucide-react";
import { Link } from "react-router-dom";
import type { DocumentItem, ToolTraceItem, TraceRecord } from "@/types";
import { TraceTimeList } from "../../../eval/web/TraceTimeList";
import { formatCount, formatLatency } from "../../../eval/web/format";

interface ScopedBannerProps {
  scopedCount: number;
  totalCount: number;
  ftsMS: number;
  fastPath?: boolean;
  scopedDocIds?: string[];
  scopedDocTitles?: string[];
  docs?: DocumentItem[];
  toolTrace?: ToolTraceItem[];
  trace?: TraceRecord;
  running?: boolean;
  onOpenSources?: () => void;
  onPreviewDoc?: (docId: string, docTitle: string) => void;
}

export function ScopedBanner({
  scopedCount,
  totalCount,
  ftsMS,
  fastPath,
  scopedDocIds,
  scopedDocTitles,
  docs,
  toolTrace,
  trace,
  running,
  onOpenSources,
  onPreviewDoc,
}: ScopedBannerProps) {
  const [open, setOpen] = useState(false);

  const docEntries: { id: string; title: string }[] = [];
  if (scopedDocIds && scopedDocIds.length > 0) {
    const byId = new Map((docs ?? []).map((d) => [d.id, d.title]));
    scopedDocIds.forEach((id, i) => {
      docEntries.push({
        id,
        title: scopedDocTitles?.[i] || byId.get(id) || id.slice(0, 8),
      });
    });
  } else if (scopedDocTitles && scopedDocTitles.length > 0) {
    scopedDocTitles.forEach((t, i) => docEntries.push({ id: String(i), title: t }));
  }

  const timingText = ftsMS > 0 ? `${ftsMS}ms` : "<1ms";
  const baseLabel = fastPath
    ? `Scoped ${scopedCount} of ${totalCount} docs · Fast Path 直读 · ${timingText}`
    : `Scoped ${scopedCount} of ${totalCount} docs · Verified via SQLite FTS5 · ${timingText}`;
  const label = trace
    ? `${baseLabel} · ${formatLatency(trace.total_ms)}${
        trace.usage_reported ? ` · ${formatCount(trace.total_tokens)} tok` : ""
      }`
    : baseLabel;

  return (
    <div className="inline-block max-w-full">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="inline-flex max-w-full items-center gap-2 rounded-full border border-line bg-subtle/75 px-3 py-1 text-[12px] font-medium text-ink-secondary transition hover:border-line-strong hover:bg-subtle hover:text-ink"
      >
        {running ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" />
        ) : fastPath ? (
          <Sparkles className="h-3.5 w-3.5 shrink-0 text-aligned" />
        ) : (
          <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-aligned" />
        )}
        <span className="truncate">{label}</span>
        {open ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        )}
      </button>

      {open && (
        <div className="animate-pop-in mt-2 rounded-xl border border-line bg-subtle/45 p-3 text-xs">
          {trace && (
            <div className={docEntries.length > 0 || (toolTrace && toolTrace.length > 0) ? "mb-3 border-b border-line pb-3" : ""}>
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-ink-secondary">调用记录</span>
                <span className="font-mono text-[10.5px] text-ink-muted">
                  {trace.usage_reported
                    ? `输入 ${formatCount(trace.input_tokens)} / 输出 ${formatCount(trace.output_tokens)}`
                    : "Token 未上报"}
                </span>
              </div>
              {trace.status !== "ok" && (
                <div className="mb-2 rounded-lg border border-conflict-border bg-conflict-soft px-2.5 py-1.5 text-[11px] text-conflict">
                  {trace.status === "canceled" ? "这次调用已取消" : "这次调用失败"}
                  {trace.error_message ? `：${trace.error_message}` : ""}
                </div>
              )}
              <TraceTimeList trace={trace} />
              <div className="mt-2.5 flex flex-wrap items-center justify-end gap-2 text-[11px]">
                <Link
                  to={`/eval?trace=${encodeURIComponent(trace.id)}`}
                  className="font-semibold text-accent hover:underline"
                >
                  查看全部调用记录 →
                </Link>
              </div>
            </div>
          )}
          {docEntries.length > 0 && (
            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-medium text-ink-secondary">
                  本次参与核验的文档（{docEntries.length}）
                </span>
                {onOpenSources && (
                  <button
                    type="button"
                    onClick={onOpenSources}
                    className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] font-medium text-accent hover:bg-accent-soft"
                  >
                    <SlidersHorizontal className="h-3 w-3" />
                    <span>调整 Sources 范围</span>
                  </button>
                )}
              </div>
              <div className="flex flex-wrap gap-1.5">
                {docEntries.map((d) => (
                  <button
                    key={d.id}
                    type="button"
                    disabled={!onPreviewDoc}
                    onClick={() => onPreviewDoc?.(d.id, d.title)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-surface px-2.5 py-1 text-[11.5px] text-ink-secondary transition hover:border-accent-border hover:text-accent disabled:cursor-default"
                  >
                    <FileText className="h-3 w-3 text-ink-muted" />
                    <span className="max-w-[200px] truncate">{d.title}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {toolTrace && toolTrace.length > 0 && (
            <div className={docEntries.length > 0 ? "mt-2.5 border-t border-line pt-2.5" : ""}>
              <div className="mb-1.5 flex items-center gap-1 font-medium text-ink-secondary">
                <Wrench className="h-3 w-3 text-ink-muted" />
                <span>检索步骤（{toolTrace.length} 步）</span>
              </div>
              <div className="space-y-1">
                {toolTrace.map((t, i) => (
                  <div
                    key={`${t.tool}-${i}`}
                    className="flex items-center justify-between gap-2 rounded-lg bg-surface/80 px-2.5 py-1 text-[11.5px]"
                  >
                    <span className="truncate text-ink-secondary">
                      <code className="mr-1.5 font-mono text-[11px] text-accent">{t.tool}</code>
                      {t.summary}
                    </span>
                    <span className="shrink-0 font-mono text-[11px] text-ink-muted">
                      {t.duration_ms}ms
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
