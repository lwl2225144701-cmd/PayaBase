import { useMemo, useState, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { Check, Copy } from "lucide-react";

interface MarkdownViewProps {
  content: string;
  className?: string;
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
    <div className="group relative my-3.5 overflow-hidden rounded-xl border border-line bg-[var(--hl-bg)]">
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
      <pre className="scrollbar-thin overflow-x-auto p-3.5 text-[13px] leading-relaxed text-[var(--hl-fg)]">
        <code className={className}>{children}</code>
      </pre>
    </div>
  );
}

export function MarkdownView({
  content,
  className,
  activeCitationMarker,
  onCitationClick,
}: MarkdownViewProps) {
  const processed = useMemo(
    () => (onCitationClick ? linkifyCitations(content) : content),
    [content, onCitationClick]
  );

  return (
    <div
      className={`min-w-0 break-words [overflow-wrap:anywhere] text-[14px] leading-7 text-ink ${className ?? ""}`}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeHighlight]}
        urlTransform={safeUrlTransform}
        components={{
          h1: ({ children }) => (
            <h1 className="mb-3 mt-5 border-b border-line/70 pb-2 text-lg font-bold tracking-tight text-ink first:mt-0">
              {children}
            </h1>
          ),
          h2: ({ children }) => (
            <h2 className="mb-2 mt-4 text-[16px] font-semibold tracking-tight text-ink first:mt-0">
              {children}
            </h2>
          ),
          h3: ({ children }) => (
            <h3 className="mb-1.5 mt-3.5 text-[14.5px] font-semibold text-ink first:mt-0">
              {children}
            </h3>
          ),
          p: ({ children }) => <p className="mb-2.5 text-ink/95 last:mb-0">{children}</p>,
          ul: ({ children }) => (
            <ul className="mb-3 ml-5 list-disc space-y-1 marker:text-accent/70">{children}</ul>
          ),
          ol: ({ children }) => (
            <ol className="mb-3 ml-5 list-decimal space-y-1 marker:text-accent/80">{children}</ol>
          ),
          li: ({ children }) => <li className="leading-7">{children}</li>,
          blockquote: ({ children }) => (
            <blockquote className="my-3 rounded-r-lg border-l-2 border-accent bg-accent-soft/50 py-2 pl-3.5 pr-3 text-ink-secondary">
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
                className="rounded-md border border-line/70 bg-subtle px-1.5 py-0.5 font-mono text-[12px] text-accent"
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
            <div className="my-3.5 overflow-x-auto rounded-xl border border-line bg-surface">
              <table className="w-full border-collapse text-left text-[13px]">{children}</table>
            </div>
          ),
          thead: ({ children }) => <thead className="bg-subtle/80 text-ink">{children}</thead>,
          th: ({ children }) => (
            <th className="border-b border-line px-3.5 py-2.5 font-semibold">{children}</th>
          ),
          td: ({ children }) => (
            <td className="border-b border-line/60 px-3.5 py-2.5 align-top text-ink-secondary">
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
              className="my-3 max-w-full rounded-xl border border-line"
              loading="lazy"
            />
          ),
          hr: () => <hr className="my-4 border-line" />,
        }}
      >
        {processed}
      </ReactMarkdown>
    </div>
  );
}
