import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp, Check, ChevronDown, FileText, Square, X } from "lucide-react";
import { useI18n } from "@/lib/i18n";
import type { DocumentItem, StudioTab } from "@/types";

interface BottomScopeBarProps {
  activeTab: StudioTab;
  variant?: "hero" | "dock";
  docs: DocumentItem[];
  scopedDocIds: string[]; // drawer-level scope (empty = all)
  busy: boolean;
  disabled?: boolean;
  onSubmit: (text: string, overrideDocIds: string[]) => void;
  onStop?: () => void;
}

export function BottomScopeBar({
  activeTab,
  variant = "dock",
  docs,
  scopedDocIds,
  busy,
  disabled,
  onSubmit,
  onStop,
}: BottomScopeBarProps) {
  const { t } = useI18n();
  const [text, setText] = useState("");
  const [mentionDocIds, setMentionDocIds] = useState<string[]>([]);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [pickerQuery, setPickerQuery] = useState("");

  const containerRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  const isHero = variant === "hero";

  useEffect(() => {
    const el = inputRef.current;
    if (!el) return;
    el.style.height = "auto";
    const minH = isHero ? 50 : 24;
    const maxH = isHero ? 150 : 120;
    el.style.height = `${Math.max(minH, Math.min(el.scrollHeight, maxH))}px`;
  }, [text, isHero]);

  useEffect(() => {
    const valid = new Set(docs.map((d) => d.id));
    setMentionDocIds((prev) => {
      const next = prev.filter((id) => valid.has(id));
      return next.length === prev.length ? prev : next;
    });
  }, [docs]);

  useEffect(() => {
    if (!pickerOpen) return;
    const onDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setPickerOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [pickerOpen]);

  const docById = useMemo(() => new Map(docs.map((d) => [d.id, d])), [docs]);

  const pickerDocs = useMemo(() => {
    const q = pickerQuery.trim().toLowerCase();
    if (!q) return docs;
    return docs.filter((d) => d.title.toLowerCase().includes(q));
  }, [docs, pickerQuery]);

  const toggleMentionDoc = (id: string) => {
    setMentionDocIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
    );
    setText((prev) => prev.replace(/@[^\s@]*$/, "").trimEnd());
    inputRef.current?.focus();
  };

  const handleInputChange = (val: string) => {
    setText(val);
    const match = /@([^\s@]*)$/.exec(val);
    if (match && docs.length > 0) {
      setPickerOpen(true);
      setPickerQuery(match[1] ?? "");
    } else if (!val.includes("@") && pickerQuery) {
      setPickerQuery("");
    }
  };

  const submitCurrent = () => {
    if (busy || disabled) return;
    const trimmed = text.trim();
    if (!trimmed) return;
    setPickerOpen(false);
    setPickerQuery("");
    onSubmit(trimmed, mentionDocIds);
    setText("");
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    submitCurrent();
  };

  const placeholder = isHero
    ? t.scopePlaceholderWelcome
    : activeTab === "ask"
      ? t.scopePlaceholderAsk
      : activeTab === "conflict_matrix"
        ? t.scopePlaceholderConflict
        : activeTab === "key_rules"
          ? t.scopePlaceholderRules
          : activeTab === "one_page_brief"
            ? t.scopePlaceholderBrief
            : t.scopePlaceholderFlashcards;

  const activeScopeCount =
    mentionDocIds.length > 0
      ? mentionDocIds.length
      : scopedDocIds.length > 0
        ? scopedDocIds.length
        : 0;

  const scopeText =
    activeScopeCount > 0 && activeScopeCount < docs.length
      ? t.scopeSelectedDocs(activeScopeCount, docs.length)
      : t.scopeAllDocs(docs.length);

  return (
    <div ref={containerRef} className="relative w-full">
      {/* Inline Document Scope Picker Popover */}
      {pickerOpen && docs.length > 0 && (
        <div
          className={[
            "animate-pop-in ceramic-card absolute left-0 right-0 z-40 max-w-md rounded-2xl p-2.5",
            isHero ? "top-full mt-2" : "bottom-full mb-2.5",
          ].join(" ")}
        >
          <div className="mb-2 flex items-center justify-between gap-2 px-1.5">
            <span className="text-[11.5px] font-medium text-ink-secondary">
              {t.scopePickerTitle(
                mentionDocIds.length || scopedDocIds.length || docs.length,
                docs.length
              )}
            </span>
            <div className="flex items-center gap-2 text-[11px]">
              {mentionDocIds.length < docs.length && (
                <button
                  type="button"
                  onClick={() => setMentionDocIds(docs.map((d) => d.id))}
                  className="font-medium text-ink-secondary hover:text-accent"
                >
                  {t.selectAll}
                </button>
              )}
              {mentionDocIds.length > 0 && (
                <button
                  type="button"
                  onClick={() => setMentionDocIds([])}
                  className="font-medium text-accent hover:underline"
                >
                  {t.reset}
                </button>
              )}
            </div>
          </div>
          <div className="scrollbar-thin max-h-56 space-y-1 overflow-y-auto">
            {pickerDocs.length === 0 ? (
              <div className="py-4 text-center text-xs text-ink-muted">{t.noMatchingDocs}</div>
            ) : (
              pickerDocs.map((doc) => {
                const selected = mentionDocIds.includes(doc.id);
                return (
                  <button
                    key={doc.id}
                    type="button"
                    onClick={() => toggleMentionDoc(doc.id)}
                    className={[
                      "flex w-full items-center gap-2 rounded-xl px-2.5 py-1.5 text-left text-xs transition",
                      selected
                        ? "bg-accent-soft font-medium text-accent"
                        : "text-ink-secondary hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]",
                    ].join(" ")}
                  >
                    <span
                      className={[
                        "flex h-4 w-4 shrink-0 items-center justify-center rounded border",
                        selected
                          ? "border-accent bg-accent text-accent-fg"
                          : "border-line-strong bg-surface",
                      ].join(" ")}
                    >
                      {selected && <Check className="h-2.5 w-2.5 stroke-[3]" />}
                    </span>
                    <FileText className="h-3.5 w-3.5 shrink-0 opacity-70" />
                    <span className="flex-1 truncate">{doc.title}</span>
                    <span className="shrink-0 font-mono text-[10.5px] opacity-65">
                      {t.sectionsUnit(doc.section_count)}
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </div>
      )}

      {/* Ceramic Floating Input Capsule */}
      <form
        onSubmit={handleSubmit}
        className={`input-capsule rounded-[16px] ${isHero ? "p-4" : "px-4 py-3"}`}
      >
        <textarea
          ref={inputRef}
          rows={isHero ? 2 : 1}
          value={text}
          disabled={disabled}
          onChange={(e) => handleInputChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              submitCurrent();
            }
          }}
          placeholder={placeholder}
          className={`scrollbar-thin block w-full resize-none bg-transparent leading-[1.6] text-ink outline-none placeholder:text-ink-muted disabled:opacity-50 ${
            isHero ? "text-[14.5px]" : "text-[14px]"
          }`}
        />

        <div className={`flex items-center justify-between gap-2 ${isHero ? "pt-2.5" : "pt-2"}`}>
          <button
            type="button"
            disabled={docs.length === 0}
            onClick={() => {
              setPickerQuery("");
              setPickerOpen((v) => !v);
            }}
            className={[
              "inline-flex items-center gap-1.5 rounded-[8px] border px-2.5 py-1 text-[12.5px] transition disabled:opacity-40",
              mentionDocIds.length > 0
                ? "border-accent-border bg-accent-soft font-medium text-accent pr-2"
                : pickerOpen
                  ? "border-accent-border bg-accent-soft text-accent"
                  : "border-line/75 bg-[#F3F6FA] text-[#475569] hover:border-line-strong hover:text-ink dark:border-white/[0.08] dark:bg-[#252529] dark:text-[#D4D4D8] dark:hover:border-white/[0.16] dark:hover:text-[#F4F4F5]",
            ].join(" ")}
            title={
              mentionDocIds.length > 0
                ? mentionDocIds.map((id) => docById.get(id)?.title ?? id).join("\n")
                : t.scopeBtnTip
            }
          >
            <span className="font-mono text-[12px] text-ink-muted">@</span>
            <span>{scopeText}</span>
            {mentionDocIds.length > 0 ? (
              <span
                role="button"
                tabIndex={0}
                onClick={(e) => {
                  e.stopPropagation();
                  setMentionDocIds([]);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.stopPropagation();
                    setMentionDocIds([]);
                  }
                }}
                className="ml-0.5 rounded p-0.5 hover:bg-accent/15"
                title={t.scopeClearTip}
                aria-label={t.scopeClearTip}
              >
                <X className="h-3 w-3" />
              </span>
            ) : (
              <ChevronDown className="h-3.5 w-3.5 text-ink-muted" />
            )}
          </button>

          {busy && onStop ? (
            <button
              type="button"
              onClick={onStop}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-conflict text-white transition hover:opacity-90"
              title={t.stopGenerating}
            >
              <Square className="h-3 w-3 fill-current" />
            </button>
          ) : (
            <button
              type="submit"
              disabled={busy || disabled || !text.trim()}
              className="sapphire-enamel flex h-8 w-8 shrink-0 items-center justify-center rounded-full disabled:cursor-not-allowed disabled:opacity-75"
              title={activeTab === "ask" ? t.sendQuestion : t.refineDeliverable}
            >
              <ArrowUp className="h-4 w-4 stroke-[2.4]" />
            </button>
          )}
        </div>
      </form>
    </div>
  );
}
