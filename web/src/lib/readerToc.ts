import { slugifyHeading } from "@/components/MarkdownView";
import type { OutlineItem } from "@/types";

export interface TocHeading {
  id: string;
  level: number;
  text: string;
  fullText?: string;
  line: number;
}

export const PAGE_HEADING_RE = /^##\s+第\s*(\d+)\s*页\s*$/;
export const PAGE_TITLE_ONLY_RE = /^第\s*\d+\s*页$/;
export const PAGE_PREFIX_RE = /^第\s*\d+\s*页\s*>\s*/;
export const PAGE_LABEL_RE = /第\s*(\d+)\s*页/;
export const CHUNK_SUFFIX_RE = /\s*\(\d+\/\d+\)$/;

export function inferPageNoAtLine(
  lines: string[],
  targetLine: number,
  fallbackHeading?: string
): number {
  if (lines.length > 0 && targetLine > 0) {
    const startIdx = Math.min(lines.length - 1, Math.max(0, targetLine - 1));
    for (let i = startIdx; i >= 0; i--) {
      const m = PAGE_HEADING_RE.exec(lines[i].trim());
      if (m) {
        const n = Number.parseInt(m[1], 10);
        if (Number.isFinite(n) && n >= 1) return n;
      }
    }
  }
  if (fallbackHeading) {
    const m = PAGE_LABEL_RE.exec(fallbackHeading);
    if (m) {
      const n = Number.parseInt(m[1], 10);
      if (Number.isFinite(n) && n >= 1) return n;
    }
  }
  return 1;
}

export function extractTocHeadings(md: string, prefix: string): TocHeading[] {
  const lines = md.split("\n");
  const out: TocHeading[] = [];
  const seen = new Map<string, number>();
  let inFence = false;

  lines.forEach((raw, idx) => {
    const trimmed = raw.trim();
    if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
      inFence = !inFence;
      return;
    }
    if (inFence) return;
    const m = /^(#{1,4})\s+(.+?)\s*#*$/.exec(trimmed);
    if (!m) return;
    const level = m[1].length;
    const text = m[2].trim();
    const base = slugifyHeading(text) || "section";
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    const id = count === 0 ? `${prefix}-${base}` : `${prefix}-${base}-${count}`;
    out.push({ id, level, text, line: idx + 1 });
  });
  return out;
}

export function buildReaderTocItems(
  fullMD: string,
  headingPrefix: string,
  isPlainText: boolean,
  outline?: OutlineItem[]
): TocHeading[] {
  if (!fullMD) return [];
  const mdHeadings = isPlainText ? [] : extractTocHeadings(fullMD, headingPrefix);
  const nonPageMdHeadings = mdHeadings.filter(
    (h) => !PAGE_HEADING_RE.test(`## ${h.text}`) && !PAGE_TITLE_ONLY_RE.test(h.text)
  );

  // Prefer backend doc.outline so the TOC count & items stay consistent with stored sections
  // (avoiding heading-only cover shells or synthetic page dividers).
  if (outline && outline.length > 0) {
    const normalized = outline
      .map((item) => {
        const cleaned = item.heading.trim().replace(PAGE_PREFIX_RE, "").trim();
        const isPage = PAGE_TITLE_ONLY_RE.test(cleaned);
        return { item, cleaned, isPage };
      })
      .filter((entry) => entry.cleaned !== "");

    const hasSemantic = normalized.some((e) => !e.isPage && e.cleaned !== "正文");
    const filtered = hasSemantic ? normalized.filter((e) => !e.isPage) : normalized;

    const items = filtered.map(({ item, cleaned }) => {
      const segments = cleaned
        .split(" > ")
        .map((s) => s.trim())
        .filter(Boolean);
      const displayText = segments.length > 0 ? segments[segments.length - 1] : cleaned;
      const isContinuationChunk =
        /\(\d+\/\d+\)$/.test(displayText) && !/\(1\/\d+\)$/.test(displayText);
      const matchKey = displayText.replace(CHUNK_SUFFIX_RE, "").trim();

      // Bind to the exact rendered Markdown heading ID when available so clicking jumps cleanly.
      const matchedHeading = isContinuationChunk
        ? undefined
        : mdHeadings.find(
            (h) =>
              h.line >= item.start_line &&
              h.line <= item.end_line &&
              h.text.trim() === matchKey
          ) ??
          nonPageMdHeadings.find((h) => h.line === item.start_line) ??
          mdHeadings.find((h) => h.line === item.start_line) ??
          nonPageMdHeadings.find((h) => h.text.trim() === matchKey);

      return {
        id: matchedHeading?.id ?? `${headingPrefix}-sec-${item.section_no}`,
        level: Math.max(1, Math.min(4, item.level || matchedHeading?.level || 1)),
        text: displayText,
        fullText: cleaned,
        line: matchedHeading?.line ?? item.start_line,
      };
    });

    if (items.length > 1) return items;
  }

  // Fallback to extracted Markdown headings, filtering out "## 第 N 页" whenever semantic
  // headings exist (only keeping page numbers for headingless / pure scanned docs).
  if (nonPageMdHeadings.length > 0) {
    return nonPageMdHeadings;
  }
  return mdHeadings;
}
