export interface ParseProgressDisplay {
  percent: number;
  stageLabel: string;
  shortLabel: string;
  indeterminate: boolean;
}

const PARSE_PAGE_RE = /解析第\s*(\d+)\s*\/\s*(\d+)\s*页/;
const CAPTION_IMG_RE = /理解第\s*(\d+)\s*\/\s*(\d+)\s*张/;
const VLM_PAGE_RE = /视觉解析第\s*(\d+)\s*\/\s*(\d+)\s*页/;

function clampRatio(done: number, total: number): number {
  if (!Number.isFinite(done) || !Number.isFinite(total) || total <= 0) return 0;
  return Math.max(0, Math.min(1, done / total));
}

/**
 * Computes a smooth 0-100 progress percentage from backend parse_status and parse_progress stage text.
 * - pending / 排队中: 5%
 * - 正在读取文件: 8%
 * - 正在解析第 d/N 页: 10% ~ 65%
 * - 正在理解第 d/M 张图示 / 正在视觉解析第 d/N 页: 65% ~ 92%
 * - 正在写入索引: 96%
 * - fallback (no ratio): 25%
 */
export function parseProgressPercent(status?: string, progressText?: string): number {
  return formatParseProgress(status, progressText, "zh").percent;
}

export function formatParseProgress(
  status?: string,
  progressText?: string,
  locale: "zh" | "en" = "zh"
): ParseProgressDisplay {
  const st = (status ?? "").trim().toLowerCase();
  const text = (progressText ?? "").trim();

  if (st === "ready") {
    const stageLabel = locale === "zh" ? "已完成" : "Ready";
    return {
      percent: 100,
      stageLabel,
      shortLabel: `${stageLabel} · 100%`,
      indeterminate: false,
    };
  }

  if (text.includes("写入索引")) {
    const stageLabel = locale === "zh" ? "写入索引" : "Indexing";
    return {
      percent: 96,
      stageLabel,
      shortLabel: `${stageLabel} · 96%`,
      indeterminate: false,
    };
  }

  const capMatch = CAPTION_IMG_RE.exec(text);
  if (capMatch) {
    const d = Number.parseInt(capMatch[1], 10);
    const total = Number.parseInt(capMatch[2], 10);
    const percent = Math.round(65 + clampRatio(d, total) * 27);
    const stageLabel = locale === "zh" ? `识图 ${d}/${total}` : `Img ${d}/${total}`;
    return {
      percent,
      stageLabel,
      shortLabel: `${stageLabel} · ${percent}%`,
      indeterminate: false,
    };
  }

  const vlmMatch = VLM_PAGE_RE.exec(text);
  if (vlmMatch) {
    const d = Number.parseInt(vlmMatch[1], 10);
    const total = Number.parseInt(vlmMatch[2], 10);
    const percent = Math.round(65 + clampRatio(d, total) * 27);
    const stageLabel = locale === "zh" ? `识图 ${d}/${total}` : `VLM ${d}/${total}`;
    return {
      percent,
      stageLabel,
      shortLabel: `${stageLabel} · ${percent}%`,
      indeterminate: false,
    };
  }

  const pageMatch = PARSE_PAGE_RE.exec(text);
  if (pageMatch) {
    const d = Number.parseInt(pageMatch[1], 10);
    const total = Number.parseInt(pageMatch[2], 10);
    const percent = Math.round(10 + clampRatio(d, total) * 55);
    const stageLabel = locale === "zh" ? `解析 ${d}/${total}` : `Parse ${d}/${total}`;
    return {
      percent,
      stageLabel,
      shortLabel: `${stageLabel} · ${percent}%`,
      indeterminate: false,
    };
  }

  if (text.includes("读取文件")) {
    const stageLabel = locale === "zh" ? "读取中" : "Reading";
    return {
      percent: 8,
      stageLabel,
      shortLabel: `${stageLabel} · 8%`,
      indeterminate: false,
    };
  }

  if (st === "pending" || text.includes("排队")) {
    const stageLabel = locale === "zh" ? "排队中" : "Queued";
    return {
      percent: 5,
      stageLabel,
      shortLabel: `${stageLabel} · 5%`,
      indeterminate: true,
    };
  }

  const stageLabel = locale === "zh" ? "解析中" : "Parsing";
  return {
    percent: 25,
    stageLabel,
    shortLabel: `${stageLabel} · 25%`,
    indeterminate: true,
  };
}
