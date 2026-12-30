import { useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  FileText,
  Loader2,
  SlidersHorizontal,
  Sparkles,
  Wrench,
} from "lucide-react";
import { useI18n } from "@/lib/i18n";
import { Link } from "react-router-dom";
import type { DocumentItem, ToolTraceItem, TraceRecord } from "@/types";
import { TraceTimeList } from "../../../eval/web/TraceTimeList";
import { formatCount, formatLatency } from "../../../eval/web/format";

interface ScopedBannerProps {
  scopedCount: number;
  totalCount: number;
  ftsMS: number;
  fastPath?: boolean;
  sectionCount?: number;
  scopedDocIds?: string[];
  scopedDocTitles?: string[];
  docs?: DocumentItem[];
  toolTrace?: ToolTraceItem[];
  trace?: TraceRecord;
  extraNotes?: string[];
  running?: boolean;
  onOpenSources?: () => void;
  onPreviewDoc?: (docId: string, docTitle: string) => void;
}

export function ScopedBanner({
  scopedCount,
  totalCount,
  ftsMS,
  fastPath,
  sectionCount,
  scopedDocIds,
  scopedDocTitles,
  docs,
  toolTrace,
  trace,
  extraNotes,
  running,
  onOpenSources,
  onPreviewDoc,
}: ScopedBannerProps) {
  const { t } = useI18n();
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
    scopedDocTitles.forEach((title, i) => docEntries.push({ id: String(i), title }));
  }

  const timingText = ftsMS > 0 ? `${ftsMS}ms` : "<1ms";
  const baseLabel = fastPath
    ? t.scopedFastPath(scopedCount, totalCount, timingText)
    : sectionCount && sectionCount > 0
      ? t.scopedFTS5WithSections(scopedCount, sectionCount, timingText)
      : t.scopedFTS5(scopedCount, totalCount, timingText);
  const label = trace
    ? `${baseLabel} · ${formatLatency(trace.total_ms)}${
        trace.usage_reported ? ` · ${formatCount(trace.total_tokens)} tok` : ""
      }`
    : baseLabel;

  return (
    <div className="block max-w-full">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="inline-flex max-w-full items-center gap-2 py-0.5 text-[12px] text-ink-secondary transition hover:text-ink"
      >
        {running ? (
          <Loader2 className="h-3 w-3 shrink-0 animate-spin text-accent" />
        ) : fastPath ? (
          <Sparkles className="h-3 w-3 shrink-0 text-aligned" />
        ) : (
          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent/75" />
        )}
        <span className="truncate">{label}</span>
        {open ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        )}
      </button>

      {open && (
        <div className="animate-pop-in mt-2.5 rounded-xl border border-line bg-[#F8FAFD] p-3 text-xs dark:border-white/[0.08] dark:bg-[#1C1C20]">
          {trace && (
            <div className="mb-3 border-b border-line pb-3">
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
                  {t.scopedDocsHeader(docEntries.length)}
                </span>
                {onOpenSources && (
                  <button
                    type="button"
                    onClick={onOpenSources}
                    className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] font-medium text-accent hover:bg-accent-soft"
                  >
                    <SlidersHorizontal className="h-3 w-3" />
                    <span>{t.adjustSourcesScope}</span>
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
                    className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-surface px-2.5 py-1 text-[11.5px] text-ink-secondary transition hover:border-accent-border hover:text-accent disabled:cursor-default dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8] dark:hover:text-[#F4F4F5]"
                  >
                    <FileText className="h-3 w-3 text-ink-muted" />
                    <span className="max-w-[200px] truncate">{d.title}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {((toolTrace && toolTrace.length > 0) || (extraNotes && extraNotes.length > 0)) && (
            <div className={docEntries.length > 0 ? "mt-2.5 border-t border-line pt-2.5" : ""}>
              {(() => {
                const realTools = (toolTrace ?? []).filter((item) => item.tool !== "note");
                const noteEntries = [
                  ...(toolTrace ?? [])
                    .filter((item) => item.tool === "note" && item.summary.trim())
                    .map((item) => item.summary.trim()),
                  ...(extraNotes ?? []).filter((n) => n.trim()),
                ];
                return (
                  <>
                    {realTools.length > 0 && (
                      <div className="mb-1.5 flex items-center gap-1 font-medium text-ink-secondary">
                        <Wrench className="h-3 w-3 text-ink-muted" />
                        <span>{t.toolStepsHeader(realTools.length)}</span>
                      </div>
                    )}
                    {noteEntries.length > 0 && (
                      <div className="mb-2 space-y-1">
                        {noteEntries.map((note, i) => (
                          <div
                            key={`note-${i}`}
                            className="rounded-lg border border-line/60 bg-surface/70 px-2.5 py-1.5 text-[11.5px] leading-relaxed text-ink-secondary dark:border-white/[0.08] dark:bg-[#141416] dark:text-[#D4D4D8]"
                          >
                            {note}
                          </div>
                        ))}
                      </div>
                    )}
                    {realTools.length > 0 && (
                      <div className="space-y-1">
                        {realTools.map((item, i) => (
                          <div
                            key={`${item.tool}-${i}`}
                            className="flex items-center justify-between gap-2 rounded-lg bg-surface/80 px-2.5 py-1 text-[11.5px] dark:bg-[#252529]/80"
                          >
                            <span className="truncate text-ink-secondary dark:text-[#D4D4D8]">
                              <code className="mr-1.5 font-mono text-[11px] text-accent dark:text-[#F4F4F5]">
                                {item.tool}
                              </code>
                              {item.summary}
                            </span>
                            <span className="shrink-0 font-mono text-[11px] text-ink-muted">
                              {item.duration_ms}ms
                            </span>
                          </div>
                        ))}
                      </div>
                    )}
                  </>
                );
              })()}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
