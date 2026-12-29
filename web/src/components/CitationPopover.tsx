import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, FileText, X } from "lucide-react";
import { leafHeading, prepareCitationSnippet } from "@/lib/snippet";
import type { Citation } from "@/types";
import { MarkdownView } from "./MarkdownView";

export interface ActiveCitationAnchor {
  citation: Citation;
  rect: {
    top: number;
    left: number;
    right: number;
    bottom: number;
    width: number;
    height: number;
  };
}

interface CitationPopoverProps {
  anchor: ActiveCitationAnchor | null;
  onClose: () => void;
  onOpenSection: (citation: Citation) => void;
}

export function CitationPopover({ anchor, onClose, onOpenSection }: CitationPopoverProps) {
  const cardRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{
    top: number;
    left: number;
    placedAbove: boolean;
    arrowLeft: number;
  }>({
    top: 0,
    left: 0,
    placedAbove: true,
    arrowLeft: 170,
  });

  useEffect(() => {
    if (!anchor) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (cardRef.current && !cardRef.current.contains(target)) {
        const btn = (target as HTMLElement)?.closest?.("[data-citation-badge]");
        if (!btn) onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onPointerDown);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onPointerDown);
    };
  }, [anchor, onClose]);

  const cleanedSnippet = useMemo(
    () => (anchor ? prepareCitationSnippet(anchor.citation.snippet, anchor.citation.heading) : ""),
    [anchor]
  );

  const sectionLabel = useMemo(
    () => (anchor ? leafHeading(anchor.citation.heading) : ""),
    [anchor]
  );

  useLayoutEffect(() => {
    if (!anchor) return;
    const cardW = Math.min(392, window.innerWidth - 24);
    const cardH = cardRef.current?.offsetHeight ?? 200;
    const anchorCenterX = anchor.rect.left + anchor.rect.width / 2;

    let left = anchorCenterX - cardW / 2;
    left = Math.max(12, Math.min(left, window.innerWidth - cardW - 12));

    const spaceAbove = anchor.rect.top - 12;
    const placedAbove =
      spaceAbove >= cardH + 10 || anchor.rect.bottom + cardH + 20 > window.innerHeight;
    const top = placedAbove
      ? Math.max(12, anchor.rect.top - cardH - 10)
      : Math.min(window.innerHeight - cardH - 12, anchor.rect.bottom + 10);

    const arrowLeft = Math.max(20, Math.min(cardW - 20, anchorCenterX - left));
    setPos({ top, left, placedAbove, arrowLeft });
  }, [anchor, cleanedSnippet]);

  if (!anchor) return null;
  const { citation } = anchor;
  const loc =
    citation.end_line > citation.start_line
      ? `§${citation.section_no} · L${citation.start_line}–${citation.end_line}`
      : `§${citation.section_no} · L${citation.start_line}`;

  return (
    <div
      ref={cardRef}
      style={{ top: pos.top, left: pos.left, width: Math.min(392, window.innerWidth - 24) }}
      className="animate-pop-in fixed z-50 rounded-2xl border border-line bg-surface p-4 shadow-popover"
      role="dialog"
      aria-label={`原文核验 ${citation.marker}`}
    >
      {/* Pointer arrow */}
      <div
        style={{ left: pos.arrowLeft - 6 }}
        className={[
          "pointer-events-none absolute h-3 w-3 rotate-45 border-line bg-surface",
          pos.placedAbove ? "-bottom-1.5 border-b border-r" : "-top-1.5 border-l border-t",
        ].join(" ")}
      />

      {/* Document & Line Header */}
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 flex items-center gap-2">
          <FileText className="h-4 w-4 shrink-0 text-ink-secondary" />
          <span
            className="truncate text-[13.5px] font-semibold text-ink"
            title={citation.doc_title}
          >
            {citation.doc_title}
          </span>
          <span className="shrink-0 font-mono text-[12px] font-medium text-ink-muted">
            · {loc}
          </span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="-mr-1 -mt-1 rounded-lg p-1 text-ink-muted transition hover:bg-subtle hover:text-ink"
          aria-label="关闭核验浮卡"
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>

      {/* Leaf Section Heading */}
      {sectionLabel && (
        <div
          className="mt-1.5 truncate pl-6 text-[12px] font-medium text-ink-secondary"
          title={citation.heading}
        >
          {sectionLabel}
        </div>
      )}

      {/* Rendered Markdown Quote Excerpt (zero raw ## or ** clutter) */}
      <div className="scrollbar-thin mt-3 max-h-44 overflow-y-auto border-l-[2.5px] border-line-strong pl-3 pr-1">
        <MarkdownView content={cleanedSnippet} variant="popover" />
      </div>

      {/* Footer Actions */}
      <div className="mt-3 flex items-center justify-between border-t border-line/60 pt-2.5">
        <span className="rounded-md bg-accent-soft px-1.5 py-0.5 font-mono text-[11px] font-semibold text-accent">
          [{citation.marker}]
        </span>
        <button
          type="button"
          onClick={() => {
            onClose();
            onOpenSection(citation);
          }}
          className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[12.5px] font-semibold text-accent transition hover:bg-accent-soft"
        >
          <span>Open Section</span>
          <ArrowRight className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  );
}
