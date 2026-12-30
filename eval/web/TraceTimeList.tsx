import { Activity } from "lucide-react";
import type { TraceRecord, TraceSpan } from "@/types";
import { formatCount, formatLatency } from "./format";

interface TraceTimeListProps {
  trace: TraceRecord;
  showHeading?: boolean;
  className?: string;
}

const STEP_LABELS: Record<string, string> = {
  scope: "Scope",
  fts: "FTS5",
  read: "Read §",
  llm: "LLM",
  cite_check: "Cite Check",
};

const STEP_CLASSES: Record<string, string> = {
  scope: "border-line bg-subtle/85",
  fts: "border-accent-border bg-accent-soft/80",
  read: "border-gap-border bg-gap-soft/80",
  llm: "border-accent-border bg-accent-soft",
  cite_check: "border-aligned-border bg-aligned-soft/80",
};

function seconds2(ms: number): string {
  return `${(Math.max(0, ms) / 1000).toFixed(2)}s`;
}

function displayLabel(span: TraceSpan, trace: TraceRecord): string {
  if (span.key === "llm") {
    return trace.llm_calls > 0 ? `LLM (TTFT ${seconds2(trace.ttft_ms)})` : "LLM";
  }
  return STEP_LABELS[span.key] ?? span.label;
}

/**
 * Screenshot-style five-step summary: labels sit above slim colored bars.
 * Only the LLM bar has a second fill for the TTFT portion; no percentage
 * chart or progress bar is drawn.
 */
export function TraceTimeList({ trace, showHeading = true, className = "" }: TraceTimeListProps) {
  const spans = trace.spans ?? [];
  const hallucinated = trace.hallucinated_citation_count ?? 0;
  return (
    <div className={`rounded-2xl border border-line bg-surface p-4 ${className}`}>
      {showHeading && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 text-[15px] font-semibold text-ink">
            <Activity className="h-4 w-4 text-accent" />
            <span>5-Step Trace Waterfall</span>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            {trace.usage_reported ? (
              <span className="font-mono text-xs text-ink-secondary">
                {formatCount(trace.total_tokens)} tok
              </span>
            ) : (
              <span className="text-[11px] text-ink-muted">Token 未上报</span>
            )}
            <span
              className={`rounded-full border px-2 py-0.5 text-[11px] font-semibold ${
                hallucinated > 0
                  ? "border-conflict-border bg-conflict-soft text-conflict"
                  : "border-aligned-border bg-aligned-soft text-aligned"
              }`}
            >
              {hallucinated} hallucinated
            </span>
          </div>
        </div>
      )}

      {spans.length === 0 ? (
        <div className="mt-3 text-xs text-ink-muted">这条记录没有步骤明细。</div>
      ) : (
        <div className="mt-3 grid w-full max-w-[1120px] grid-cols-2 gap-x-2.5 gap-y-3 sm:grid-cols-[0.95fr_0.95fr_0.95fr_1.75fr_0.9fr]">
          {spans.map((span) => {
            const skipped = span.status === "skipped";
            const isLLM = span.key === "llm";
            const fillPct = isLLM
              ? Math.min(100, Math.max(0, Math.round((trace.ttft_ms / Math.max(1, span.duration_ms)) * 100)))
              : 0;
            return (
              <div
                key={span.key}
                className={`min-w-0 ${isLLM ? "col-span-2 sm:col-span-1" : ""}`}
              >
                <div className="mb-1.5 truncate text-[10.5px] font-medium leading-tight text-ink-secondary">
                  {displayLabel(span, trace)}
                </div>
                <div
                  title={span.detail || undefined}
                  className={`relative flex h-8 items-center overflow-hidden rounded-md border px-2.5 font-mono text-[13px] font-semibold ${
                    STEP_CLASSES[span.key] ?? "border-line bg-subtle/60"
                  }`}
                >
                  {isLLM && trace.llm_calls > 0 && !skipped && (
                    <span
                      className="absolute inset-y-0 left-0 bg-accent/30"
                      style={{ width: `${fillPct}%` }}
                    />
                  )}
                  <span className={`relative z-10 ${skipped ? "text-ink-muted" : "text-ink"}`}>
                    {skipped ? "跳过" : formatLatency(span.duration_ms)}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
