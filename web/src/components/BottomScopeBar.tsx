import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp, Check, FileText, Square, Target, X } from "lucide-react";
import type { DocumentItem, StudioTab } from "@/types";

interface BottomScopeBarProps {
  activeTab: StudioTab;
  docs: DocumentItem[];
  scopedDocIds: string[]; // drawer-level scope (empty = all)
  busy: boolean;
  disabled?: boolean;
  onSubmit: (text: string, overrideDocIds: string[]) => void;
  onStop?: () => void;
}

const PLACEHOLDERS: Record<StudioTab, string> = {
  conflict_matrix: "微调冲突矩阵（如「聚焦 SLA 与性能指标」），或输入 @ 指定文档...",
  key_rules: "微调规则表（如「重点提炼审批与金额红线」），或输入 @ 指定文档...",
  one_page_brief: "微调一页纸综述（如「改为给管理层汇报视角」），或输入 @ 指定文档...",
  flashcards: "微调核查闪卡（如「补充异常与回滚场景题」），或输入 @ 指定文档...",
  ask: "向当前知识库自由提问，或输入 @ 指定文档范围...",
};

export function BottomScopeBar({
  activeTab,
  docs,
  scopedDocIds,
  busy,
  disabled,
  onSubmit,
  onStop,
}: BottomScopeBarProps) {
  const [text, setText] = useState("");
  const [mentionDocIds, setMentionDocIds] = useState<string[]>([]);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [pickerQuery, setPickerQuery] = useState("");

  const containerRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  // Clean up mentionDocIds if KB changed and docs no longer exist.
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
    // Strip trailing "@..." trigger text if user picked via typing @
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

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || disabled) return;
    const trimmed = text.trim();
    if (!trimmed) return;
    setPickerOpen(false);
    setPickerQuery("");
    onSubmit(trimmed, mentionDocIds);
    setText("");
  };

  const effectiveBadgeCount = mentionDocIds.length > 0 ? mentionDocIds.length : scopedDocIds.length;

  return (
    <div ref={containerRef} className="relative mx-auto w-full max-w-3xl px-4 pb-4 pt-2">
      {/* Inline @Scope Document Picker Popover */}
      {pickerOpen && docs.length > 0 && (
        <div className="animate-pop-in absolute bottom-full left-4 right-4 mb-2 max-w-md rounded-2xl border border-line bg-surface p-2.5 shadow-popover">
          <div className="mb-2 flex items-center justify-between gap-2 px-1.5">
            <span className="text-[11.5px] font-semibold text-ink-secondary">
              @Scope 指定本次文档范围（已选 {mentionDocIds.length || scopedDocIds.length || docs.length}/{docs.length}）
            </span>
            <div className="flex items-center gap-2 text-[11px]">
              {mentionDocIds.length < docs.length && (
                <button
                  type="button"
                  onClick={() => setMentionDocIds(docs.map((d) => d.id))}
                  className="font-medium text-ink-secondary hover:text-accent"
                >
                  全选
                </button>
              )}
              {mentionDocIds.length > 0 && (
                <button
                  type="button"
                  onClick={() => setMentionDocIds([])}
                  className="font-medium text-accent hover:underline"
                >
                  重置
                </button>
              )}
            </div>
          </div>
          <div className="scrollbar-thin max-h-56 space-y-1 overflow-y-auto">
            {pickerDocs.length === 0 ? (
              <div className="py-4 text-center text-xs text-ink-muted">未匹配到文档</div>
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
                        ? "bg-accent-soft text-accent font-medium"
                        : "text-ink-secondary hover:bg-subtle hover:text-ink",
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
                    <span className="truncate flex-1">{doc.title}</span>
                    <span className="shrink-0 font-mono text-[10.5px] opacity-65">
                      {doc.section_count} 节
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </div>
      )}

      {/* Main Floating Capsule (always clean single row, never stacks doc chips above) */}
      <form
        onSubmit={handleSubmit}
        className="flex items-center gap-2.5 rounded-full border border-line bg-surface py-2 pl-2.5 pr-2 shadow-float transition focus-within:border-accent/70 focus-within:ring-4 focus-within:ring-accent/10"
      >
        <div className="inline-flex shrink-0 items-center">
          <button
            type="button"
            disabled={docs.length === 0}
            onClick={() => {
              setPickerQuery("");
              setPickerOpen((v) => !v);
            }}
            className={[
              "inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-[12.5px] font-semibold transition disabled:opacity-40",
              mentionDocIds.length > 0
                ? "border-accent-border bg-accent-soft text-accent pr-2"
                : pickerOpen
                  ? "border-accent-border bg-accent-soft text-accent"
                  : "border-accent-border/70 bg-accent-soft/75 text-accent hover:bg-accent-soft",
            ].join(" ")}
            title={
              mentionDocIds.length > 0
                ? `已指定 ${mentionDocIds.length} 篇文档：\n${mentionDocIds
                    .map((id) => docById.get(id)?.title ?? id)
                    .join("\n")}`
                : "点击或输入 @ 指定本次参与的文档范围"
            }
          >
            <Target className="h-3.5 w-3.5" />
            <span>
              {mentionDocIds.length > 0
                ? `@Scope (${mentionDocIds.length})`
                : effectiveBadgeCount > 0
                  ? `@Scope (${effectiveBadgeCount})`
                  : "@Scope"}
            </span>
            {mentionDocIds.length > 0 && (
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
                className="ml-0.5 rounded-full p-0.5 hover:bg-accent/15"
                title="清除本次临时范围"
                aria-label="清除本次临时范围"
              >
                <X className="h-3 w-3" />
              </span>
            )}
          </button>
        </div>

        <input
          ref={inputRef}
          type="text"
          value={text}
          disabled={disabled}
          onChange={(e) => handleInputChange(e.target.value)}
          placeholder={PLACEHOLDERS[activeTab]}
          className="min-w-0 flex-1 bg-transparent text-[13.5px] text-ink outline-none placeholder:text-ink-muted disabled:opacity-50"
        />

        {busy && onStop ? (
          <button
            type="button"
            onClick={onStop}
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-conflict text-white shadow-card transition hover:opacity-90"
            title="停止生成"
          >
            <Square className="h-3.5 w-3.5 fill-current" />
          </button>
        ) : (
          <button
            type="submit"
            disabled={busy || disabled || !text.trim()}
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-accent text-accent-fg shadow-card transition hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-35"
            title={activeTab === "ask" ? "发送提问" : "按指令微调当前成品"}
          >
            <ArrowUp className="h-4.5 w-4.5 stroke-[2.4]" />
          </button>
        )}
      </form>
    </div>
  );
}
