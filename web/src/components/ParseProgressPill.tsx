import { Loader2 } from "lucide-react";
import type { ParseProgressDisplay } from "@/lib/parseProgress";

interface ParseProgressPillProps {
  progress: ParseProgressDisplay;
  rawProgressText?: string;
}

export function ParseProgressPill({ progress, rawProgressText }: ParseProgressPillProps) {
  const fullLabel = rawProgressText || progress.shortLabel;
  return (
    <div
      role="progressbar"
      aria-valuenow={progress.percent}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-label={fullLabel}
      title={fullLabel}
      className="relative inline-flex h-7 shrink-0 items-center gap-1.5 overflow-hidden rounded-[8px] border border-[#DCE3EE] bg-[#F4F7FC] px-2.5 text-[11.5px] font-medium text-[#1E293B] select-none dark:border-white/[0.10] dark:bg-white/[0.06] dark:text-zinc-200"
    >
      <Loader2 className="h-3 w-3 shrink-0 animate-spin text-[#284CB0] dark:text-[#60A5FA]" />
      <span className="max-w-[92px] truncate leading-none">{progress.stageLabel}</span>
      <span className="shrink-0 font-mono text-[11px] tabular-nums leading-none text-[#284CB0] dark:text-zinc-400">
        {progress.percent}%
      </span>
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 bottom-0 h-[2.5px] bg-slate-200/80 dark:bg-white/[0.08]"
      >
        <span
          className={[
            "block h-full bg-[#284CB0] transition-[width] duration-300 ease-out dark:bg-[#60A5FA]",
            progress.indeterminate ? "animate-pulse" : "",
          ].join(" ")}
          style={{ width: `${progress.percent}%` }}
        />
      </span>
    </div>
  );
}
