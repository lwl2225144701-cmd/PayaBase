import { useMemo, useState, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { Check, Copy } from "lucide-react";
import "highlight.js/styles/github.css";

interface MarkdownViewProps {
  content: string;
  className?: string;
  onCitationClick?: (marker: string) => void;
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
 * Turn [S1], [S2] markers outside fenced code blocks into clickable markdown links
 * so they render cleanly as inline interactive badges without touching raw HTML.
 */
function linkifyCitations(md: string): string {
  const parts = md.split(/(```[\s\S]*?```)/g);
  return parts
    .map((part, i) => {
      if (i % 2 === 1) return part; // keep code fences untouched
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

  const handleCopy = () => {
    void navigator.clipboard?.writeText(code);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="group relative my-3 overflow-hidden rounded-lg border border-slate-200 bg-slate-50/90">
      <button
        type="button"
        onClick={handleCopy}
        className="absolute right-2 top-2 flex h-7 items-center gap-1 rounded-md border border-slate-200 bg-white/90 px-2 text-xs text-slate-600 opacity-0 shadow-sm transition group-hover:opacity-100 hover:bg-slate-50"
        title="复制代码"
      >
        {copied ? (
          <>
            <Check className="h-3.5 w-3.5 text-emerald-600" />
            <span>已复制</span>
          </>
        ) : (
          <>
            <Copy className="h-3.5 w-3.5" />
            <span>复制</span>
          </>
        )}
      </button>
      <pre className="overflow-x-auto p-3.5 text-[13px] leading-relaxed">
        <code className={className}>{children}</code>
      </pre>
    </div>
  );
}

export function MarkdownView({ content, className, onCitationClick }: MarkdownViewProps) {
  const processed = useMemo(
    () => (onCitationClick ? linkifyCitations(content) : content),
    [content, onCitationClick]
  );

  return (
    <div className={`min-w-0 break-words [overflow-wrap:anywhere] text-[14px] leading-7 text-slate-800 ${className ?? ""}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeHighlight]}
        urlTransform={safeUrlTransform}
        components={{
          h1: ({ children }) => <h1 className="mb-3 mt-4 text-xl font-bold text-slate-900 first:mt-0">{children}</h1>,
          h2: ({ children }) => <h2 className="mb-2.5 mt-4 text-lg font-semibold text-slate-900 first:mt-0">{children}</h2>,
          h3: ({ children }) => <h3 className="mb-2 mt-3 text-base font-semibold text-slate-900 first:mt-0">{children}</h3>,
          p: ({ children }) => <p className="mb-2.5 last:mb-0">{children}</p>,
          ul: ({ children }) => <ul className="mb-2.5 ml-5 list-disc space-y-1">{children}</ul>,
          ol: ({ children }) => <ol className="mb-2.5 ml-5 list-decimal space-y-1">{children}</ol>,
          li: ({ children }) => <li className="leading-7">{children}</li>,
          blockquote: ({ children }) => (
            <blockquote className="my-3 border-l-4 border-indigo-300 bg-indigo-50/40 py-1.5 pl-3.5 pr-2 text-slate-600">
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
                className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[12.5px] text-indigo-700"
                {...props}
              >
                {children}
              </code>
            );
          },
          pre: ({ children }) => {
            const child = Array.isArray(children) ? children[0] : children;
            if (child && typeof child === "object" && "props" in child) {
              const props = (child as { props?: { className?: string; children?: ReactNode } }).props ?? {};
              return <CodeBlock className={props.className}>{props.children}</CodeBlock>;
            }
            return (
              <pre className="my-3 overflow-x-auto rounded-lg border bg-slate-50 p-3 text-xs">
                {children}
              </pre>
            );
          },
          table: ({ children }) => (
            <div className="my-3 overflow-x-auto rounded-lg border border-slate-200">
              <table className="w-full border-collapse text-left text-[13px]">{children}</table>
            </div>
          ),
          thead: ({ children }) => <thead className="bg-slate-50 text-slate-700">{children}</thead>,
          th: ({ children }) => <th className="border-b border-slate-200 px-3 py-2 font-semibold">{children}</th>,
          td: ({ children }) => <td className="border-b border-slate-100 px-3 py-2 align-top text-slate-700">{children}</td>,
          a: ({ href, children }) => {
            if (href?.startsWith("#citation-") && onCitationClick) {
              const marker = href.replace("#citation-", "");
              return (
                <button
                  type="button"
                  onClick={() => onCitationClick(marker)}
                  className="mx-0.5 inline-flex -translate-y-0.5 items-center rounded bg-indigo-100 px-1.5 py-0.2 font-mono text-[11px] font-semibold text-indigo-700 transition hover:bg-indigo-600 hover:text-white"
                  title={`查看来源引用 ${marker}`}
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
                className="text-indigo-600 underline decoration-indigo-300 underline-offset-2 hover:text-indigo-800"
              >
                {children}
              </a>
            );
          },
          img: ({ src, alt }) => (
            <img
              src={src}
              alt={alt ?? ""}
              className="my-2 max-w-full rounded-lg border border-slate-200"
              loading="lazy"
            />
          ),
          hr: () => <hr className="my-4 border-slate-200" />,
        }}
      >
        {processed}
      </ReactMarkdown>
    </div>
  );
}
