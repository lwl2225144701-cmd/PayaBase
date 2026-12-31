import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, ExternalLink, X } from "lucide-react";
import { parseFeishuSourceMeta } from "@/lib/feishu";
import { useI18n } from "@/lib/i18n";
import { leafHeading, prepareCitationSnippet } from "@/lib/snippet";
import type { Citation, DocumentItem } from "@/types";
import { FeishuLogo } from "./FeishuLogo";
import { MarkdownView } from "./MarkdownView";

export interface ActiveCitationAnchor {
  citation: Citation;
  instanceId: string;
  rect: {
    top: number;
    left: number;
    right: number;
    bottom: number;
    width: number;
    height: number;
  };
}

interface CitationCardProps {
  citation: Citation;
  doc?: DocumentItem;
  onClose?: () => void;
  onOpenSection: (citation: Citation) => void;
  className?: string;
}

/**
 * Glass-ceramic原文核查卡 — used both in the desktop right-margin column (sticky)
 * and inside the floating popover on narrow screens / deliverable views.
 */
export function CitationCard({
  citation,
  doc,
  onClose,
  onOpenSection,
  className = "",
}: CitationCardProps) {
  const { locale, t } = useI18n();

  const cleanedSnippet = useMemo(
    () => prepareCitationSnippet(citation.snippet, citation.heading),
    [citation]
  );

  const sectionLabel = useMemo(() => leafHeading(citation.heading), [citation]);
  const isFeishu = doc?.source_type === "feishu";
  const feishuMeta = useMemo(() => (isFeishu ? parseFeishuSourceMeta(doc) : null), [isFeishu, doc]);

  const lineBadge =
    citation.start_line > 0
      ? `L${citation.start_line}–L${citation.end_line || citation.start_line}`
      : `§${citation.section_no}`;

  return (
    <div className={`ceramic-card overflow-hidden rounded-[16px] ${className}`}>
      {/* Ceramic Band Header */}
      <div className="flex items-center justify-between gap-2 border-b border-line/70 bg-[#F7F9FD] px-4 py-2.5 dark:border-white/[0.08] dark:bg-[#1C1C20]">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="sapphire-enamel shrink-0 rounded-[6px] px-1.5 py-0.5 font-mono text-[11px] font-medium leading-tight">
            {citation.marker}
          </span>
          {isFeishu && (
            <span className="feishu-badge inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[9.5px] font-semibold leading-none">
              <FeishuLogo className="h-2.5 w-2.5" />
              FEISHU
            </span>
          )}
          <span
            className="truncate text-[12.5px] font-semibold text-ink"
            title={citation.doc_title}
          >
            {citation.doc_title}
          </span>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <span className="rounded-[5px] border border-line bg-surface px-1.5 py-0.5 font-mono text-[11px] text-ink-secondary dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#8E8E93]">
            {lineBadge}
          </span>
          {onClose && (
            <button
              type="button"
              onClick={onClose}
              className="rounded-md p-0.5 text-ink-muted transition hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
              aria-label={t.closePopover}
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      </div>

      {/* Body: Section Title + Icy Sapphire Highlighted Excerpt + Footer */}
      <div className="space-y-3 p-4">
        {sectionLabel && (
          <div className="truncate text-[12px] font-medium text-ink-secondary">
            § {citation.section_no} {sectionLabel}
          </div>
        )}

        <div className="highlight-quote scrollbar-thin max-h-56 overflow-y-auto rounded-r-[6px] py-2 pl-3 pr-2.5">
          <MarkdownView content={cleanedSnippet} variant="popover" />
        </div>

        <div className="flex items-center justify-between gap-2 pt-1 text-[12.5px]">
          <button
            type="button"
            onClick={() => {
              onClose?.();
              onOpenSection(citation);
            }}
            className="inline-flex items-center gap-1 font-medium text-accent transition hover:underline"
          >
            <span>{t.openSection}</span>
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
          {isFeishu && feishuMeta?.web_url ? (
            <a
              href={feishuMeta.web_url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 text-[11.5px] text-ink-secondary transition hover:text-accent"
            >
              <span>{locale === "zh" ? "飞书原文" : "Feishu Doc"}</span>
              <ExternalLink className="h-3 w-3" />
            </a>
          ) : (
            <span className="font-mono text-[10.5px] text-ink-muted">{t.ftsDirectCite}</span>
          )}
        </div>
      </div>
    </div>
  );
}

interface CitationPopoverProps {
  anchor: ActiveCitationAnchor | null;
  doc?: DocumentItem;
  onClose: () => void;
  onOpenSection: (citation: Citation) => void;
}

export function CitationPopover({ anchor, doc, onClose, onOpenSection }: CitationPopoverProps) {
  const { t } = useI18n();
  const cardRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number }>({
    top: 0,
    left: 0,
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
    const onScroll = (e: Event) => {
      if (cardRef.current && cardRef.current.contains(e.target as Node)) return;
      onClose();
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onPointerDown);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [anchor, onClose]);

  useLayoutEffect(() => {
    if (!anchor) return;
    const cardW = Math.min(360, window.innerWidth - 24);
    const cardH = cardRef.current?.offsetHeight ?? 230;
    const gap = 10;

    const anchorCenterX = anchor.rect.left + anchor.rect.width / 2;
    let left = anchorCenterX - cardW / 2;
    left = Math.max(12, Math.min(left, window.innerWidth - cardW - 12));

    let top = anchor.rect.top - cardH - gap;
    if (top < 64) {
      top = Math.min(window.innerHeight - cardH - 12, anchor.rect.bottom + gap);
    }

    setPos({ top, left });
  }, [anchor]);

  if (!anchor) return null;

  return (
    <div
      ref={cardRef}
      style={{ top: pos.top, left: pos.left, width: "min(360px, calc(100vw - 24px))" }}
      className="animate-pop-in fixed z-50"
      role="dialog"
      aria-label={t.citationTitleAria(anchor.citation.marker)}
    >
      <CitationCard
        citation={anchor.citation}
        doc={doc}
        onClose={onClose}
        onOpenSection={onOpenSection}
      />
    </div>
  );
}
