import { useMemo, useState, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeHighlight from "rehype-highlight";
import rehypeKatex from "rehype-katex";
import "katex/dist/katex.min.css";
import { Check, Copy } from "lucide-react";
import { useI18n } from "@/lib/i18n";

interface MarkdownViewProps {
  content: string;
  className?: string;
  variant?: "chat" | "document" | "popover";
  headingPrefix?: string;
  assetVersion?: string | number;
  activeCitationId?: string;
  citationScopeId?: string;
  onCitationClick?: (marker: string, anchorEl: HTMLElement, instanceId: string) => void;
}

function getTextContent(node: unknown): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(getTextContent).join("");
  if (node && typeof node === "object" && "props" in node) {
    return getTextContent((node as { props?: { children?: unknown } }).props?.children);
  }
  return "";
}

/**
 * Gently repairs common CJK + punctuation bold spacing glitches emitted by LLMs
 * (e.g. "实施**默认拒绝出站（Default-Deny Egress） **网络策略") outside code blocks/inline code.
 * Walks genuine left-to-right **...** pairs so adjacent spans like "**A** **B**" are never merged.
 */
function normalizeBoldMarkdown(md: string): string {
  const openPunctRe = /^[(\["'（【「『“《]/;
  const closePunctRe = /[)\]"'）】」』”》.。!！?？:：;；,%％]$/;
  const wordOrCjkRe = /[\u4e00-\u9fffA-Za-z0-9]/;

  const fenceParts = md.split(/(```[\s\S]*?```)/g);
  return fenceParts
    .map((part, fi) => {
      if (fi % 2 === 1) return part;
      const codeParts = part.split(/(`[^`\n]+`)/g);
      return codeParts
        .map((seg, ci) => {
          if (ci % 2 === 1) return seg;
          return seg.replace(
            /\*\*([^\n*]+(?:\*(?!\*)[^\n*]*)*)\*\*/g,
            (match, inner: string, offset: number, full: string) => {
              const trimmed = inner.trim();
              if (!trimmed) return match;
              const prevCh = offset > 0 ? full[offset - 1] : "";
              const nextCh = full[offset + match.length] ?? "";
              const leadSpace = openPunctRe.test(trimmed) && wordOrCjkRe.test(prevCh) ? " " : "";
              const trailSpace = closePunctRe.test(trimmed) && wordOrCjkRe.test(nextCh) ? " " : "";
              return `${leadSpace}**${trimmed}**${trailSpace}`;
            }
          );
        })
        .join("");
    })
    .join("");
}

/**
 * Converts common safe inline HTML formatting tags (<strong>, <em>, <code>, <u>, <del>,
 * <a>, <sup>/<sub>, <br>, <p align=...>) outside fenced/inline code blocks into standard
 * Markdown so snippets, popovers, and imported docs never display raw HTML markup.
 */
function normalizeInlineHTMLCaptions(md: string): string {
  const fenceParts = md.split(/(```[\s\S]*?```)/g);
  return fenceParts
    .map((part, fi) => {
      if (fi % 2 === 1) return part;
      const codeSpans: string[] = [];
      let seg = part.replace(/`[^`\n]+`/g, (span) => {
        const idx = codeSpans.length;
        codeSpans.push(span);
        return `\u0000PBCS${idx}\u0000`;
      });
      seg = seg
        .replace(
          /^\s*<(?:p|div)\s+align=["']?(?:center|left|right)["']?\s*>([\s\S]*?)<\/(?:p|div)>\s*$/gim,
          (_, inner: string) => {
            const clean = inner
              .replace(/&nbsp;/gi, " ")
              .replace(/\s+/g, " ")
              .trim();
            if (!clean) return "";
            return clean.startsWith("![") ? clean : `**${clean}**`;
          }
        )
        .replace(/^\s*<p>([\s\S]*?)<\/p>\s*$/gim, (_, inner: string) => inner.trim())
        .replace(/^\s*<\/?div(?:\s+align=["']?(?:center|left|right)["']?)?\s*>\s*$/gim, "")
        .replace(
          /<a\b[^>]*\bhref=(?:"([^"]+)"|'([^']+)')[^>]*>([^<]*)<\/a>/gi,
          (_, h1: string, h2: string, text: string) => `[${(text || h1 || h2).trim()}](${(h1 || h2).trim()})`
        )
        .replace(/<(?:strong|b)>([\s\S]*?)<\/(?:strong|b)>/gi, (_, inner: string) =>
          inner.trim() ? `**${inner.trim()}**` : ""
        )
        .replace(/<(?:em|i)>([\s\S]*?)<\/(?:em|i)>/gi, (_, inner: string) =>
          inner.trim() ? `*${inner.trim()}*` : ""
        )
        .replace(/<(?:del|s)>([\s\S]*?)<\/(?:del|s)>/gi, (_, inner: string) =>
          inner.trim() ? `~~${inner.trim()}~~` : ""
        )
        .replace(/<code>([\s\S]*?)<\/code>/gi, "`$1`")
        .replace(/<u>([\s\S]*?)<\/u>/gi, "$1")
        .replace(/<\/?(?:sup|sub)>/gi, "")
        .replace(/<br\s*\/?>/gi, "  \n")
        .replace(/&nbsp;/gi, " ");

      for (let i = 0; i < codeSpans.length; i++) {
        seg = seg.split(`\u0000PBCS${i}\u0000`).join(codeSpans[i]);
      }
      return seg;
    })
    .join("");
}

function linkifyCitations(md: string): string {
  const parts = md.split(/(```[\s\S]*?```)/g);
  let seq = 0;
  return parts
    .map((part, i) => {
      if (i % 2 === 1) return part;
      return part.replace(/\[S(\d{1,3})\](?!\()/g, (_, num: string) => {
        seq++;
        return `[S${num}](#citation-S${num}-${seq})`;
      });
    })
    .join("");
}

function safeUrlTransform(url: string): string {
  if (url.startsWith("data:image/") || url.startsWith("#citation-")) {
    return url;
  }
  return defaultUrlTransform(url);
}

export function slugifyHeading(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s-]/gu, "")
    .replace(/\s+/g, "-")
    .slice(0, 64);
}

function CodeBlock({ className, children }: { className?: string; children: ReactNode }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const code = getTextContent(children).replace(/\n$/, "");
  const lang = /language-(\w+)/.exec(className ?? "")?.[1] ?? "";

  const handleCopy = () => {
    void navigator.clipboard?.writeText(code);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="group relative my-4 overflow-hidden rounded-xl border border-line bg-[var(--hl-bg)]">
      <div className="flex items-center justify-between border-b border-line/70 px-3.5 py-1.5 text-[11px] text-ink-muted">
        <span className="font-mono uppercase tracking-wider">{lang || "code"}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-xs text-ink-secondary transition hover:bg-surface hover:text-ink dark:hover:bg-white/[0.06]"
          title={t.copyCode}
        >
          {copied ? (
            <>
              <Check className="h-3.5 w-3.5 text-aligned" />
              <span>{t.copiedCode}</span>
            </>
          ) : (
            <>
              <Copy className="h-3.5 w-3.5" />
              <span>{t.copyCode}</span>
            </>
          )}
        </button>
      </div>
      <pre className="scrollbar-thin overflow-x-auto p-4 text-[13px] leading-relaxed text-[var(--hl-fg)]">
        <code className={className}>{children}</code>
      </pre>
    </div>
  );
}

export function MarkdownView({
  content,
  className,
  variant = "chat",
  headingPrefix,
  assetVersion,
  activeCitationId,
  citationScopeId = "md",
  onCitationClick,
}: MarkdownViewProps) {
  const { t } = useI18n();
  const isDoc = variant === "document";
  const isPop = variant === "popover";

  const processed = useMemo(() => {
    const cleaned = normalizeBoldMarkdown(normalizeInlineHTMLCaptions(content));
    return onCitationClick ? linkifyCitations(cleaned) : cleaned;
  }, [content, onCitationClick]);

  const seenSlugs = new Map<string, number>();
  const makeHeadingId = (children: ReactNode): string | undefined => {
    if (!headingPrefix) return undefined;
    const base = slugifyHeading(getTextContent(children)) || "section";
    const count = seenSlugs.get(base) ?? 0;
    seenSlugs.set(base, count + 1);
    return count === 0 ? `${headingPrefix}-${base}` : `${headingPrefix}-${base}-${count}`;
  };

  return (
    <div
      className={[
        "min-w-0 break-words [overflow-wrap:anywhere]",
        isDoc
          ? "text-[15.5px] leading-[1.78] text-ink dark:text-[#D4D4D8]"
          : isPop
            ? "text-[13.5px] leading-[1.75] text-ink dark:text-[#D4D4D8]"
            : "text-[14.5px] leading-[1.78] text-[#1E293B] dark:text-[#D4D4D8]",
        className ?? "",
      ].join(" ")}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[rehypeHighlight, [rehypeKatex, { strict: false, throwOnError: false }]]}
        urlTransform={safeUrlTransform}
        components={{
          h1: ({ children }) => (
            <h1
              id={makeHeadingId(children)}
              className={
                isDoc
                  ? "mb-5 mt-2 scroll-mt-6 text-[26px] font-bold leading-snug tracking-tight text-ink first:mt-0"
                  : isPop
                    ? "mb-1.5 mt-2 text-[13.5px] font-semibold text-ink first:mt-0"
                    : "mb-3 mt-5 border-b border-line/70 pb-2 text-lg font-bold tracking-tight text-ink first:mt-0"
              }
            >
              {children}
            </h1>
          ),
          h2: ({ children }) => {
            const id = makeHeadingId(children);
            const headingText = getTextContent(children).trim();
            if (isDoc && /^第\s*\d+\s*页$/.test(headingText)) {
              return (
                <div
                  id={id}
                  className="my-6 flex scroll-mt-6 select-none items-center gap-3 first:mt-0"
                  role="separator"
                  aria-label={headingText}
                >
                  <span className="h-px flex-1 bg-line/70 dark:bg-white/[0.08]" />
                  <span className="rounded-full border border-line/80 bg-subtle/60 px-2.5 py-0.5 font-mono text-[11px] font-medium text-ink-muted dark:border-white/[0.08] dark:bg-[#1C1C20] dark:text-[#8E8E93]">
                    {headingText}
                  </span>
                  <span className="h-px flex-1 bg-line/70 dark:bg-white/[0.08]" />
                </div>
              );
            }
            return (
              <h2
                id={id}
                className={
                  isDoc
                    ? "mb-3.5 mt-9 scroll-mt-6 text-[20px] font-bold leading-snug tracking-tight text-ink first:mt-0"
                    : isPop
                      ? "mb-1 mt-2 text-[13px] font-semibold text-ink first:mt-0"
                      : "mb-2.5 mt-6 text-[16.5px] font-bold tracking-tight text-ink first:mt-0"
                }
              >
                {children}
              </h2>
            );
          },
          h3: ({ children }) => (
            <h3
              id={makeHeadingId(children)}
              className={
                isDoc
                  ? "mb-2.5 mt-7 scroll-mt-6 text-[16.5px] font-semibold leading-snug text-ink first:mt-0"
                  : isPop
                    ? "mb-1 mt-1.5 text-[13px] font-semibold text-ink first:mt-0"
                    : "mb-2 mt-5 text-[15px] font-semibold text-ink first:mt-0"
              }
            >
              {children}
            </h3>
          ),
          h4: ({ children }) => (
            <h4
              id={makeHeadingId(children)}
              className={
                isDoc
                  ? "mb-2 mt-5 scroll-mt-6 text-[15px] font-semibold text-ink first:mt-0"
                  : isPop
                    ? "mb-1 mt-1.5 text-[12.5px] font-semibold text-ink first:mt-0"
                    : "mb-1.5 mt-3 text-sm font-semibold text-ink first:mt-0"
              }
            >
              {children}
            </h4>
          ),
          p: ({ children }) => {
            const shortMeta = isDoc && getTextContent(children).trim().length <= 42;
            return (
              <p
                className={
                  isDoc
                    ? `${shortMeta ? "mb-2" : "mb-3.5"} text-ink/90 dark:text-[#D4D4D8] last:mb-0`
                    : isPop
                      ? "mb-1.5 text-ink-secondary dark:text-[#D4D4D8] last:mb-0"
                      : "mb-3.5 text-ink/90 dark:text-[#D4D4D8] last:mb-0"
                }
              >
                {children}
              </p>
            );
          },
          strong: ({ children }) => <strong className="font-semibold text-ink">{children}</strong>,
          ul: ({ children }) => (
            <ul
              className={
                isDoc
                  ? "mb-4 ml-6 list-disc space-y-2 marker:text-ink-muted"
                  : isPop
                    ? "mb-1.5 ml-4 list-disc space-y-0.5 marker:text-ink-muted"
                    : "mb-3.5 ml-5 list-disc space-y-1.5 marker:text-ink-muted/80"
              }
            >
              {children}
            </ul>
          ),
          ol: ({ children }) => (
            <ol
              className={
                isDoc
                  ? "mb-4 ml-6 list-decimal space-y-2 marker:text-ink-muted"
                  : isPop
                    ? "mb-1.5 ml-4 list-decimal space-y-0.5 marker:text-ink-muted"
                    : "mb-3.5 ml-5 list-decimal space-y-1.5 marker:text-ink-muted/90"
              }
            >
              {children}
            </ol>
          ),
          li: ({ children }) => (
            <li
              className={
                isDoc
                  ? "pl-1 leading-[1.8] text-ink/90 dark:text-[#D4D4D8]"
                  : isPop
                    ? "leading-[1.65] dark:text-[#D4D4D8]"
                    : "pl-0.5 leading-[1.75] text-ink/90 dark:text-[#D4D4D8]"
              }
            >
              {children}
            </li>
          ),
          blockquote: ({ children }) => (
            <blockquote
              className={
                isDoc
                  ? "highlight-quote my-4 rounded-r-[8px] py-2.5 pl-4 pr-3.5 text-[15px] leading-[1.82] text-[#1E293B] dark:text-[#D4D4D8] [&>p]:mb-1.5 [&>p:last-child]:mb-0"
                  : isPop
                    ? "my-1.5 border-l-2 border-line-strong pl-2.5 text-ink-secondary dark:text-[#D4D4D8]"
                    : "highlight-quote my-3 rounded-r-[8px] py-2 pl-3.5 pr-3 text-[#1E293B] dark:text-[#D4D4D8]"
              }
            >
              {children}
            </blockquote>
          ),
          code: ({ className: codeClass, children, ...props }) => {
            if (codeClass && /language-/.test(codeClass)) {
              return (
                <code className={codeClass} {...props}>
                  {children}
                </code>
              );
            }
            return (
              <code
                className={
                  isDoc
                    ? "rounded-[5px] border border-[#DCE3EE] bg-[#F1F5FA] px-1.5 py-0.5 font-mono text-[13px] text-[#1E3A8A] dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8]"
                    : isPop
                      ? "rounded border border-[#DCE3EE] bg-[#F1F5FA] px-1 py-0.2 font-mono text-[11.5px] text-[#1E3A8A] dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8]"
                      : "rounded-[5px] border border-[#DCE3EE] bg-[#F1F5FA] px-1.5 py-0.5 font-mono text-[12.5px] text-[#1E3A8A] dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8]"
                }
                {...props}
              >
                {children}
              </code>
            );
          },
          pre: ({ children }) => {
            const child = Array.isArray(children) ? children[0] : children;
            if (child && typeof child === "object" && "props" in child) {
              const props =
                (child as { props?: { className?: string; children?: ReactNode } }).props ?? {};
              return <CodeBlock className={props.className}>{props.children}</CodeBlock>;
            }
            return (
              <pre className="my-3 overflow-x-auto rounded-xl border border-line bg-[var(--hl-bg)] p-3 text-xs">
                {children}
              </pre>
            );
          },
          table: ({ children }) => (
            <div className="my-5 overflow-x-auto rounded-xl border border-line/85 bg-surface dark:border-white/[0.08] dark:bg-[#141416]">
              <table className="md-table w-full border-collapse text-left text-[13.5px] [&_tbody_tr:last-child_td]:border-b-0">
                {children}
              </table>
            </div>
          ),
          thead: ({ children }) => (
            <thead className="bg-subtle/55 text-ink dark:bg-[#1C1C20] dark:text-[#F4F4F5]">
              {children}
            </thead>
          ),
          th: ({ children }) => (
            <th className="border-b border-line/85 px-4 py-2.5 text-[12.5px] font-semibold text-ink-secondary dark:border-white/[0.08] dark:text-[#D4D4D8]">
              {children}
            </th>
          ),
          td: ({ children }) => {
            const plainLen = getTextContent(children).trim().length;
            return (
              <td
                data-short-cell={plainLen > 0 && plainLen <= 14 ? "true" : undefined}
                className="border-b border-line/60 px-4 py-2.5 align-top leading-relaxed text-ink/90 dark:border-white/[0.08] dark:text-[#D4D4D8]"
              >
                {children}
              </td>
            );
          },
          a: ({ href, children }) => {
            if (href?.startsWith("#citation-") && onCitationClick) {
              const token = href.replace("#citation-", ""); // e.g. "S6-3"
              const marker = token.split("-")[0];
              const instanceId = `${citationScopeId}:${token}`;
              const isActive = activeCitationId === instanceId;
              return (
                <button
                  type="button"
                  data-citation-badge={marker}
                  onClick={(e) => {
                    e.stopPropagation();
                    onCitationClick(marker, e.currentTarget, instanceId);
                  }}
                  className={[
                    "mx-0.5 inline-flex -translate-y-[1px] items-center justify-center rounded-[5px] px-1.5 py-[3px] font-mono text-[11px] font-medium leading-none",
                    isActive ? "cite-pill-active" : "cite-pill",
                  ].join(" ")}
                  title={t.clickCitationTip(marker)}
                >
                  {marker}
                </button>
              );
            }
            return (
              <a
                href={href}
                target="_blank"
                rel="noopener noreferrer"
                className="text-accent underline decoration-accent-border underline-offset-2 hover:opacity-85"
              >
                {children}
              </a>
            );
          },
          img: ({ src, alt }) => {
            let finalSrc = src;
            if (
              finalSrc &&
              assetVersion !== undefined &&
              finalSrc.startsWith("/api/kbs/") &&
              finalSrc.includes("/assets/")
            ) {
              const sep = finalSrc.includes("?") ? "&" : "?";
              finalSrc = `${finalSrc}${sep}v=${encodeURIComponent(String(assetVersion))}`;
            }
            return (
              <img
                src={finalSrc}
                alt={alt ?? ""}
                className="my-4 max-w-full rounded-xl border border-line"
                loading="lazy"
              />
            );
          },
          hr: () => <hr className={isDoc ? "my-7 border-line/80" : "my-5 border-line/70"} />,
        }}
      >
        {processed}
      </ReactMarkdown>
    </div>
  );
}
