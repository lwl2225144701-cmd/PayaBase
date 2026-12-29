import type { ReactNode } from "react";
import type { Citation } from "@/types";

interface InlineCitedTextProps {
  text: string;
  citations: Citation[];
  activeMarker?: string;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement) => void;
  className?: string;
}

const TOKEN_RE = /(\[S\d{1,3}\]|\*\*[^*]+\*\*|`[^`]+`)/g;

export function InlineCitedText({
  text,
  citations,
  activeMarker,
  onCitationClick,
  className,
}: InlineCitedTextProps) {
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
      const isActive = activeMarker === marker;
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
            onCitationClick(cit, e.currentTarget);
          }}
          className={[
            "mx-0.5 inline-flex items-center rounded-md px-1.5 py-0.2 font-mono text-[11.5px] font-semibold transition",
            isActive
              ? "bg-accent text-accent-fg ring-2 ring-accent/30"
              : "bg-accent-soft text-accent hover:bg-accent hover:text-accent-fg",
          ].join(" ")}
          title={`${cit.doc_title} · §${cit.section_no} · L${cit.start_line}–${cit.end_line}`}
        >
          [{marker}]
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
          className="rounded bg-subtle px-1 py-0.2 font-mono text-[12px] text-accent"
        >
          {part.slice(1, -1)}
        </code>
      );
    }

    return <span key={idx}>{part}</span>;
  });

  return <span className={className}>{nodes}</span>;
}
