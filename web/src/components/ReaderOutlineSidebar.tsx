import { useMemo } from "react";
import type { TocHeading } from "@/lib/readerToc";

interface ReaderOutlineSidebarProps {
  items: TocHeading[];
  headerLabel: string;
  ariaLabel: string;
  onSelect: (item: TocHeading) => void;
}

export function ReaderOutlineSidebar({
  items,
  headerLabel,
  ariaLabel,
  onSelect,
}: ReaderOutlineSidebarProps) {
  const minLevel = useMemo(
    () => (items.length > 0 ? Math.min(...items.map((i) => i.level)) : 1),
    [items]
  );

  return (
    <nav
      className="scrollbar-thin hidden w-60 shrink-0 overflow-y-auto border-r border-line/70 bg-[#F8FAFD]/70 px-3 py-5 dark:border-white/[0.08] dark:bg-[#18181B] sm:block"
      aria-label={ariaLabel}
    >
      <div className="mb-2.5 px-2 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
        {headerLabel}
      </div>
      <div className="space-y-0.5">
        {items.map((item, idx) => (
          <button
            key={`${item.id}-${item.line}-${idx}`}
            type="button"
            onClick={() => onSelect(item)}
            style={{ paddingLeft: `${Math.max(0, item.level - minLevel) * 12 + 8}px` }}
            className="block w-full truncate rounded-lg py-1.5 pr-2 text-left text-[12.5px] text-ink-secondary transition hover:bg-ink/[0.045] hover:text-accent dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={item.fullText ?? item.text}
          >
            {item.text}
          </button>
        ))}
      </div>
    </nav>
  );
}
