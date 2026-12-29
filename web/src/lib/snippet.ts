/**
 * Extract the most specific (leaf) heading from a breadcrumb path like
 * "Doc Title > Chapter 1 > 1.1 Subsection".
 */
export function leafHeading(heading?: string): string {
  const raw = (heading ?? "").trim();
  if (!raw || raw === "正文") return "";
  const parts = raw.split(/\s*>\s*/).filter(Boolean);
  return parts[parts.length - 1] ?? raw;
}

/**
 * Clean a section snippet for rich compact Markdown display inside citation popovers:
 * 1. Removes redundant leading ATX heading line(s) already shown in the popover header.
 * 2. Balances unclosed trailing ** / ` caused by rune-budget truncation.
 */
export function prepareCitationSnippet(rawSnippet: string, heading?: string): string {
  let text = (rawSnippet ?? "").trim().replace(/^["“]+|["”]+$/g, "");
  if (!text) return "";

  const lines = text.split("\n");
  const leaf = leafHeading(heading).toLowerCase();

  // Drop leading ATX heading line if there is body text below it (the heading is shown above).
  while (lines.length > 1 && /^\s*#{1,6}\s+/.test(lines[0])) {
    const firstText = lines[0].replace(/^\s*#{1,6}\s+/, "").replace(/\s*#+\s*$/, "").trim().toLowerCase();
    // Drop if it matches the leaf heading or is simply the section's opening title line.
    if (!leaf || firstText === leaf || leaf.includes(firstText) || firstText.includes(leaf)) {
      lines.shift();
      while (lines.length > 1 && lines[0].trim() === "") lines.shift();
    } else {
      break;
    }
  }

  // If only a heading line remained, strip the raw '#' prefix so it reads cleanly.
  if (lines.length === 1 && /^\s*#{1,6}\s+/.test(lines[0])) {
    lines[0] = lines[0].replace(/^\s*#{1,6}\s+/, "").replace(/\s*#+\s*$/, "").trim();
  }

  text = lines.join("\n").trim();

  // Fix unbalanced bold (**...**) or inline code (`...`) when backend truncated mid-span.
  const hasTrailingEllipsis = text.endsWith("...");
  const core = hasTrailingEllipsis ? text.slice(0, -3).trimEnd() : text;
  let balanced = core;

  const backtickCount = (balanced.match(/(?<!`)`(?!`)/g) ?? []).length;
  if (backtickCount % 2 === 1) {
    balanced += "`";
  }
  const boldCount = (balanced.match(/\*\*/g) ?? []).length;
  if (boldCount % 2 === 1) {
    // If ending right after a stray "**", remove it; otherwise close it.
    if (balanced.endsWith("**")) {
      balanced = balanced.slice(0, -2).trimEnd();
    } else {
      balanced += "**";
    }
  }

  return hasTrailingEllipsis ? `${balanced}...` : balanced;
}

/**
 * Strip raw Markdown punctuation for plain-text single-block previews (e.g. FTS5 search hits).
 */
export function stripMarkdownSyntax(raw: string): string {
  return (raw ?? "")
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/^\s*#{1,6}\s+/gm, "")
    .replace(/^\s*>\s?/gm, "")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/\*([^*]+)\*/g, "$1")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/\|/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}
