import type { ConnectorState, DocumentItem, FeishuSourceMeta } from "@/types";

export function parseFeishuSourceMeta(
  doc?: Pick<DocumentItem, "source_meta_json"> | null
): FeishuSourceMeta {
  if (!doc?.source_meta_json) return {};
  try {
    const parsed = JSON.parse(doc.source_meta_json) as FeishuSourceMeta;
    return parsed && typeof parsed === "object" ? parsed : {};
  } catch {
    return {};
  }
}

export function connectorStatusDotClass(state?: ConnectorState): string {
  switch (state) {
    case "connected":
      return "bg-aligned";
    case "logged_out":
      return "bg-warn";
    default:
      return "bg-ink-muted";
  }
}

export function formatShortTime(iso?: string, locale: "zh" | "en" = "zh"): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;

  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  if (diffMs >= 0 && diffMs < 60_000) {
    return locale === "zh" ? "刚刚" : "Just now";
  }
  if (diffMs >= 0 && diffMs < 3_600_000) {
    const mins = Math.floor(diffMs / 60_000);
    return locale === "zh" ? `${mins} 分钟前` : `${mins}m ago`;
  }

  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  const isSameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (isSameDay) {
    return locale === "zh" ? `今天 ${hh}:${mm}` : `Today ${hh}:${mm}`;
  }

  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  const isYesterday =
    d.getFullYear() === yesterday.getFullYear() &&
    d.getMonth() === yesterday.getMonth() &&
    d.getDate() === yesterday.getDate();
  if (isYesterday) {
    return locale === "zh" ? `昨天 ${hh}:${mm}` : `Yesterday ${hh}:${mm}`;
  }

  const mo = String(d.getMonth() + 1).padStart(2, "0");
  const da = String(d.getDate()).padStart(2, "0");
  return `${mo}-${da}`;
}
