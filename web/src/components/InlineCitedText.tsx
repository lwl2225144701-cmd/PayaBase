import { useId, type ReactNode } from "react";
import type { Citation } from "@/types";

interface InlineCitedTextProps {
  text: string;
  citations: Citation[];
  activeCitationId?: string;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement, instanceId: string) => void;
  className?: string;
}

const TOKEN_RE = /(\[S\d{1,3}\]|\*\*[^*]+\*\*|`[^`]+`)/g;

export function InlineCitedText({
  text,
  citations,
  activeCitationId,
  onCitationClick,
  className,
}: InlineCitedTextProps) {
  const scopeId = useId();
  if (!text) return null;

  const citationMap = new Map<string, Citation>();
  for (const c of citations) {
    citationMap.set(c.marker, c);
  }

  const parts = text.split(TOKEN_RE);
  const nodes: ReactNode[] = parts.map((part, idx) => {
    if (!part) return null;

    const citMatch = /^\[(S\d{1,3})\]$/.exec(part);
    if (citMatch) {
      const marker = citMatch[1];
      const cit = citationMap.get(marker);
      const instanceId = `${scopeId}:${marker}-${idx}`;
      const isActive = activeCitationId === instanceId;
      if (!cit) {
        return (
          <span
            key={idx}
            className="mx-0.5 inline-flex items-center rounded px-1 py-0.2 font-mono text-[11px] font-medium text-ink-muted"
          >
            [{marker}]
          </span>
        );
      }
      return (
        <button
          key={idx}
          type="button"
          data-citation-badge={marker}
          onClick={(e) => {
            e.stopPropagation();
            onCitationClick(cit, e.currentTarget, instanceId);
          }}
          className={[
            "mx-0.5 inline-flex -translate-y-[1px] items-center justify-center rounded-[5px] px-1.5 py-[3px] font-mono text-[11px] font-medium leading-none",
            isActive ? "cite-pill-active" : "cite-pill",
          ].join(" ")}
          title={`${cit.doc_title} · §${cit.section_no} · L${cit.start_line}–${cit.end_line}`}
        >
          {marker}
        </button>
      );
    }

    if (part.startsWith("**") && part.endsWith("**") && part.length > 4) {
      return (
        <strong key={idx} className="font-semibold text-ink">
          {part.slice(2, -2)}
        </strong>
      );
    }

    if (part.startsWith("`") && part.endsWith("`") && part.length > 2) {
      return (
        <code
          key={idx}
          className="rounded bg-subtle px-1 py-0.2 font-mono text-[12px] text-accent dark:border dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8]"
        >
          {part.slice(1, -1)}
        </code>
      );
    }

    return <span key={idx}>{part}</span>;
  });

  return <span className={className}>{nodes}</span>;
}
