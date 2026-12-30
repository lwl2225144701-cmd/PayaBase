import type { TraceRecord } from "@/types";

export function formatLatency(ms: number): string {
  if (!Number.isFinite(ms) || ms < 1000) return `${Math.max(0, Math.round(ms || 0))}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

export function formatCount(n: number): string {
  return Number(n || 0).toLocaleString("en-US");
}

export function formatTraceTime(value: string): string {
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

export function traceKindLabel(kind: string): string {
  return kind === "deliverable" ? "成品生成" : "问答";
}

export function traceLabel(trace: TraceRecord): string {
  if (trace.kind === "deliverable") {
    const names: Record<string, string> = {
      conflict_matrix: "冲突矩阵",
      key_rules: "核心规则",
      one_page_brief: "一页纸简报",
      flashcards: "复习闪卡",
    };
    return names[trace.label] ?? trace.label ?? "成品生成";
  }
  return trace.label || "未命名问题";
}
