import { useMemo, useState, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { Check, Copy } from "lucide-react";

interface MarkdownViewProps {
  content: string;
  className?: string;
  variant?: "chat" | "document" | "popover";
  headingPrefix?: string;
  activeCitationMarker?: string;
  onCitationClick?: (marker: string, anchorEl: HTMLElement) => void;
}

function getTextContent(node: unknown): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(getTextContent).join("");
  if (node && typeof node === "object" && "props" in node) {
    return getTextContent((node as { props?: { children?: unknown } }).props?.children);
  }
  return "";
}

function linkifyCitations(md: string): string {
  const parts = md.split(/(```[\s\S]*?```)/g);
  return parts
    .map((part, i) => {
      if (i % 2 === 1) return part;
      return part.replace(/\[S(\d{1,3})\](?!\()/g, "[S$1](#citation-S$1)");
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
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-xs text-ink-secondary transition hover:bg-surface hover:text-ink"
          title="复制代码"
        >
          {copied ? (
            <>
              <Check className="h-3.5 w-3.5 text-aligned" />
              <span>已复制</span>
            </>
          ) : (
            <>
              <Copy className="h-3.5 w-3.5" />
              <span>复制</span>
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
  activeCitationMarker,
  onCitationClick,
}: MarkdownViewProps) {
  const isDoc = variant === "document";
  const isPop = variant === "popover";
  const processed = useMemo(
    () => (onCitationClick ? linkifyCitations(content) : content),
    [content, onCitationClick]
  );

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
          ? "text-[15.5px] leading-[1.85] text-ink"
          : isPop
            ? "text-[13px] leading-[1.68] text-ink-secondary"
            : "text-[14px] leading-7 text-ink",
        className ?? "",
      ].join(" ")}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeHighlight]}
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
          h2: ({ children }) => (
            <h2
              id={makeHeadingId(children)}
              className={
                isDoc
                  ? "mb-3.5 mt-9 scroll-mt-6 text-[20px] font-bold leading-snug tracking-tight text-ink first:mt-0"
                  : isPop
                    ? "mb-1 mt-2 text-[13px] font-semibold text-ink first:mt-0"
                    : "mb-2 mt-4 text-[16px] font-semibold tracking-tight text-ink first:mt-0"
              }
            >
              {children}
            </h2>
          ),
          h3: ({ children }) => (
            <h3
              id={makeHeadingId(children)}
              className={
                isDoc
                  ? "mb-2.5 mt-7 scroll-mt-6 text-[16.5px] font-semibold leading-snug text-ink first:mt-0"
                  : isPop
                    ? "mb-1 mt-1.5 text-[13px] font-semibold text-ink first:mt-0"
                    : "mb-1.5 mt-3.5 text-[14.5px] font-semibold text-ink first:mt-0"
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
          p: ({ children }) => (
            <p
              className={
                isDoc
                  ? "mb-4 text-ink/90 last:mb-0"
                  : isPop
                    ? "mb-1.5 text-ink-secondary last:mb-0"
                    : "mb-2.5 text-ink/95 last:mb-0"
              }
            >
              {children}
            </p>
          ),
          strong: ({ children }) => <strong className="font-semibold text-ink">{children}</strong>,
          ul: ({ children }) => (
            <ul
              className={
                isDoc
                  ? "mb-4 ml-6 list-disc space-y-2 marker:text-ink-muted"
                  : isPop
                    ? "mb-1.5 ml-4 list-disc space-y-0.5 marker:text-ink-muted"
                    : "mb-3 ml-5 list-disc space-y-1 marker:text-accent/70"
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
                    : "mb-3 ml-5 list-decimal space-y-1 marker:text-accent/80"
              }
            >
              {children}
            </ol>
          ),
          li: ({ children }) => (
            <li
              className={
                isDoc
                  ? "pl-1 leading-[1.8] text-ink/90"
                  : isPop
                    ? "leading-[1.65]"
                    : "leading-7"
              }
            >
              {children}
            </li>
          ),
          blockquote: ({ children }) => (
            <blockquote
              className={
                isDoc
                  ? "my-4 border-l-[3px] border-line-strong pl-4 py-0.5 text-[15px] leading-[1.85] text-ink/85 [&>p]:mb-1.5 [&>p:last-child]:mb-0"
                  : isPop
                    ? "my-1.5 border-l-2 border-line-strong pl-2.5 text-ink-secondary"
                    : "my-3 rounded-r-lg border-l-2 border-accent bg-accent-soft/50 py-2 pl-3.5 pr-3 text-ink-secondary"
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
                    ? "rounded-md border border-line/90 bg-subtle/85 px-1.5 py-0.5 font-mono text-[13px] text-ink"
                    : isPop
                      ? "rounded border border-line/80 bg-subtle px-1 py-0.2 font-mono text-[11.5px] text-ink"
                      : "rounded-md border border-line/70 bg-subtle px-1.5 py-0.5 font-mono text-[12px] text-accent"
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
            <div className="my-5 overflow-x-auto rounded-xl border border-line bg-surface">
              <table className="w-full border-collapse text-left text-[13.5px]">{children}</table>
            </div>
          ),
          thead: ({ children }) => <thead className="bg-subtle/75 text-ink">{children}</thead>,
          th: ({ children }) => (
            <th className="border-b border-line px-4 py-2.5 font-semibold">{children}</th>
          ),
          td: ({ children }) => (
            <td className="border-b border-line/60 px-4 py-2.5 align-top leading-relaxed text-ink-secondary">
              {children}
            </td>
          ),
          a: ({ href, children }) => {
            if (href?.startsWith("#citation-") && onCitationClick) {
              const marker = href.replace("#citation-", "");
              const isActive = activeCitationMarker === marker;
              return (
                <button
                  type="button"
                  data-citation-badge={marker}
                  onClick={(e) => {
                    e.stopPropagation();
                    onCitationClick(marker, e.currentTarget);
                  }}
                  className={[
                    "mx-0.5 inline-flex -translate-y-0.5 items-center rounded-md px-1.5 py-0.2 font-mono text-[11px] font-semibold transition",
                    isActive
                      ? "bg-accent text-accent-fg ring-2 ring-accent/30"
                      : "bg-accent-soft text-accent hover:bg-accent hover:text-accent-fg",
                  ].join(" ")}
                  title={`点击核验来源 [${marker}]`}
                >
                  [{marker}]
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
          img: ({ src, alt }) => (
            <img
              src={src}
              alt={alt ?? ""}
              className="my-4 max-w-full rounded-xl border border-line"
              loading="lazy"
            />
          ),
          hr: () => (
            <hr className={isDoc ? "my-7 border-line/80" : "my-4 border-line"} />
          ),
        }}
      >
        {processed}
      </ReactMarkdown>
    </div>
  );
}
