import { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowRight,
  ArrowUpRight,
  Check,
  ChevronDown,
  Copy,
  Download,
  FileText,
  History,
  Loader2,
  MessageSquarePlus,
  Trash2,
} from "lucide-react";
import { useI18n } from "@/lib/i18n";
import type {
  ChatMessage,
  Citation,
  ConflictMatrixPayload,
  Conversation,
  Deliverable,
  DeliverableKind,
  DocumentItem,
  ScopeMeta,
} from "@/types";
import { BottomScopeBar } from "./BottomScopeBar";
import { MarkdownView } from "./MarkdownView";
import { ScopedBanner } from "./ScopedBanner";

interface AskToolbarActionsProps {
  conversations: Conversation[];
  activeConvId: string;
  hasMessages: boolean;
  onSelectConv: (convId: string) => void;
  onNewConv: () => void;
  onDeleteConv: (convId: string) => void;
  onExportConversation: () => void;
}

export function AskToolbarActions({
  conversations,
  activeConvId,
  hasMessages,
  onSelectConv,
  onNewConv,
  onDeleteConv,
  onExportConversation,
}: AskToolbarActionsProps) {
  const { t } = useI18n();
  const [convMenuOpen, setConvMenuOpen] = useState(false);
  const convMenuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!convMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (convMenuRef.current && !convMenuRef.current.contains(e.target as Node)) {
        setConvMenuOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [convMenuOpen]);

  return (
    <div className="flex shrink-0 items-center gap-1">
      <div ref={convMenuRef} className="relative">
        <button
          type="button"
          onClick={() => setConvMenuOpen((v) => !v)}
          className="inline-flex items-center gap-1 whitespace-nowrap rounded-lg px-2 py-1.5 text-[13px] text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
          title={t.historyLabel}
        >
          <History className="h-3.5 w-3.5 shrink-0 opacity-75 sm:hidden" />
          <span className="hidden sm:inline">
            {conversations.length > 0
              ? `${t.historyLabel} (${conversations.length})`
              : t.historyLabel}
          </span>
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
        </button>

        {convMenuOpen && (
          <div className="animate-pop-in ceramic-card absolute right-0 top-full z-40 mt-1.5 w-72 rounded-2xl p-1.5">
            <div className="mb-1 flex items-center justify-between px-2 py-1 text-[11px] font-semibold text-ink-muted">
              <span>{t.kbConversationsCount(conversations.length)}</span>
              <button
                type="button"
                onClick={() => {
                  setConvMenuOpen(false);
                  onNewConv();
                }}
                className="text-accent hover:underline"
              >
                + {t.newConversation}
              </button>
            </div>
            <div className="scrollbar-thin max-h-60 space-y-0.5 overflow-y-auto">
              {conversations.length === 0 ? (
                <div className="py-4 text-center text-xs text-ink-muted">{t.noConversations}</div>
              ) : (
                conversations.map((c) => (
                  <div
                    key={c.id}
                    onClick={() => {
                      setConvMenuOpen(false);
                      onSelectConv(c.id);
                    }}
                    className={`group flex cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs transition ${
                      c.id === activeConvId
                        ? "bg-accent-soft font-semibold text-accent"
                        : "text-ink-secondary hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
                    }`}
                  >
                    <span className="truncate">{c.title || t.newChatTitle}</span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        onDeleteConv(c.id);
                      }}
                      className="rounded p-1 text-ink-muted opacity-0 transition hover:bg-conflict-soft hover:text-conflict group-hover:opacity-100"
                      title={t.deleteConv}
                    >
                      <Trash2 className="h-3 w-3" />
                    </button>
                  </div>
                ))
              )}
            </div>
          </div>
        )}
      </div>

      <button
        type="button"
        onClick={onNewConv}
        className="inline-flex items-center gap-1 whitespace-nowrap rounded-lg px-2 py-1.5 text-[13px] font-medium text-ink transition hover:bg-ink/[0.045] dark:hover:bg-white/[0.06]"
        title={t.newConversation}
      >
        <MessageSquarePlus className="h-3.5 w-3.5 sm:hidden" />
        <span className="hidden sm:inline">+ {t.newConversation}</span>
      </button>

      {hasMessages && (
        <button
          type="button"
          onClick={onExportConversation}
          className="inline-flex items-center gap-1 whitespace-nowrap rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
          title={t.exportMD}
          aria-label={t.exportMD}
        >
          <Download className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}

const KNOWN_ACRONYMS = new Set([
  "ai",
  "mcp",
  "a2a",
  "sdk",
  "api",
  "owasp",
  "rag",
  "llm",
  "kv",
  "sla",
  "sql",
  "fts5",
  "v1",
  "v2",
  "v3",
]);

const KNOWN_BRAND_CASE: Record<string, string> = {
  openai: "OpenAI",
  langgraph: "LangGraph",
  anthropic: "Anthropic",
  google: "Google",
  deepseek: "DeepSeek",
  sqlite: "SQLite",
};

const TRAILING_FILLER_WORDS = new Set([
  "and",
  "or",
  "of",
  "the",
  "for",
  "with",
  "in",
  "on",
  "to",
  "a",
  "an",
  "practical",
  "guide",
]);

/**
 * Strips raw file extensions, numeric prefixes, and dangling connector words
 * so starter prompts read like natural human questions (never raw `.md` filenames).
 */
function humanizeDocTopic(rawTitle: string): string {
  const noExt = rawTitle.replace(/\.(md|markdown|txt|docx|pdf)$/i, "");
  const noPrefix = noExt.replace(/^\d+[-_.\s]+/, "").trim();
  if (!noPrefix) return noExt;
  if (/[\u4e00-\u9fff]/.test(noPrefix)) {
    return noPrefix.replace(/[-_]+/g, " ").trim();
  }
  const words = noPrefix.split(/[-_]+/).filter(Boolean).slice(0, 3);
  while (words.length > 1 && TRAILING_FILLER_WORDS.has(words[words.length - 1].toLowerCase())) {
    words.pop();
  }
  return words
    .map((w) => {
      const low = w.toLowerCase();
      if (KNOWN_BRAND_CASE[low]) return KNOWN_BRAND_CASE[low];
      if (KNOWN_ACRONYMS.has(low)) return low.toUpperCase();
      return low.charAt(0).toUpperCase() + low.slice(1);
    })
    .join(" ");
}

const ZH_TRANSITION_RE =
  /(?:^|[。！!]\s*)(?:好的[，,。！!]?\s*)?(?:我来|我先|我会|我再|让我|先|接下来[，,]?\s*(?:我|再|会|来)?|下面[，,]?\s*(?:我|再)?|现在[，,]?\s*(?:我|再)?|为了|首先[，,]?\s*我|同时[，,]?\s*我).{0,90}(?:检索|查询|搜索|查找|查看|阅读|读取|补充|核对|确认|定位|对比|翻阅|拉取)/;
const EN_TRANSITION_RE =
  /(?:^|[.!]\s*)(?:Sure[,!.]?\s*)?(?:Let me|I'll|I will|First,?\s*(?:let me|I'll)|Next,?\s*(?:let me|I'll|I will)|Now\s*(?:let me|I'll)).{0,90}(?:search|check|read|look up|retrieve|fetch|inspect|compare|review)/i;

/**
 * Separates historical or residual multi-round retrieval transition monologues
 * (e.g. "我来检索这两篇文档…", "接下来，我再补充…") out of the main answer body
 * so they can be folded neatly inside the FTS5 trace panel.
 */
function splitRetrievalMonologue(
  content: string,
  hasToolTrace: boolean
): { notes: string[]; body: string } {
  if (!hasToolTrace || !content.trim()) return { notes: [], body: content };
  const paragraphs = content.split(/\n{2,}/);
  if (paragraphs.length <= 1) return { notes: [], body: content };

  const notes: string[] = [];
  let idx = 0;
  while (idx < paragraphs.length - 1) {
    const p = paragraphs[idx].trim();
    if (
      !p ||
      p.length > 180 ||
      p.startsWith("#") ||
      p.startsWith("|") ||
      p.startsWith("-") ||
      p.startsWith("*") ||
      p.startsWith(">") ||
      /\[S\d+\]/.test(p)
    ) {
      break;
    }
    if (ZH_TRANSITION_RE.test(p) || EN_TRANSITION_RE.test(p)) {
      notes.push(p);
      idx++;
      continue;
    }
    break;
  }

  if (notes.length === 0) return { notes: [], body: content };
  return {
    notes,
    body: paragraphs.slice(idx).join("\n\n").trimStart(),
  };
}

interface AskViewProps {
  kbName: string;
  docs: DocumentItem[];
  scopedDocIds: string[];
  deliverables: Partial<Record<DeliverableKind, Deliverable>>;
  messages: ChatMessage[];
  streaming: boolean;
  liveScope: ScopeMeta | null;
  activeToolLabel: string;
  activeCitationId?: string;
  onQuickPrompt: (prompt: string) => void;
  onSubmitHero: (text: string, overrideDocIds: string[]) => void;
  onStop?: () => void;
  onJumpDeliverable: (kind: DeliverableKind) => void;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement, instanceId: string) => void;
  onOpenSources: () => void;
  onPreviewDoc: (docId: string, docTitle: string) => void;
}

export function AskView({
  kbName,
  docs,
  scopedDocIds,
  deliverables,
  messages,
  streaming,
  liveScope,
  activeToolLabel,
  activeCitationId,
  onQuickPrompt,
  onSubmitHero,
  onStop,
  onJumpDeliverable,
  onCitationClick,
  onOpenSources,
  onPreviewDoc,
}: AskViewProps) {
  const { locale, t } = useI18n();
  const bottomRef = useRef<HTMLDivElement>(null);
  const [copiedMsgId, setCopiedMsgId] = useState("");

  useEffect(() => {
    if (!streaming) return;
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages.length, streaming]);

  const kbStats = useMemo(() => {
    let totalSections = 0;
    let totalChars = 0;
    for (const d of docs) {
      totalSections += d.section_count || 0;
      totalChars += d.char_count || 0;
    }
    const charsLabel =
      locale === "zh"
        ? totalChars >= 10000
          ? `${(totalChars / 10000).toFixed(1)} 万字`
          : `${totalChars.toLocaleString()} 字`
        : totalChars >= 1000
          ? `${(totalChars / 1000).toFixed(1)}k chars`
          : `${totalChars} chars`;
    return { totalSections, charsLabel };
  }, [docs, locale]);

  const conflictSummaryCount = useMemo(() => {
    const cached = deliverables.conflict_matrix;
    if (!cached || cached.format !== "json" || !cached.content) return 0;
    const payload = cached.content as ConflictMatrixPayload;
    const conflicts = (payload.rows ?? []).filter((r) => r.status === "conflict").length;
    return conflicts > 0 ? conflicts : (payload.rows ?? []).length;
  }, [deliverables.conflict_matrix]);

  const starterPrompts = useMemo(() => {
    const t0 = docs[0] ? humanizeDocTopic(docs[0].title) : "";
    const t1 = docs[1] ? humanizeDocTopic(docs[1].title) : "";
    const t2 = docs[2] ? humanizeDocTopic(docs[2].title) : "";
    return [
      t1 && t2
        ? t.askStarter2Docs(t1, t2)
        : t0 && t1
          ? t.askStarter2Docs(t0, t1)
          : t.askStarter2Fallback,
      t0 ? t.askStarter1Doc(t0) : t.askStarter1KB(kbName),
      t.askStarter3(docs.length),
    ];
  }, [docs, kbName, t]);

  const handleCopyMessage = (msgId: string, content: string) => {
    void navigator.clipboard?.writeText(content);
    setCopiedMsgId(msgId);
    window.setTimeout(() => {
      setCopiedMsgId((prev) => (prev === msgId ? "" : prev));
    }, 1500);
  };

  // ==================== Welcome Hub State (Centered Frameless Focus) ====================
  if (messages.length === 0) {
    return (
      <div className="mx-auto w-full max-w-[680px] px-6 pt-12 pb-16 sm:pt-14">
        <div className="mb-7 text-center">
          <div className="mb-2.5 font-mono text-[12px] text-ink-secondary">
            {t.welcomeMetaLine(docs.length, kbStats.totalSections, kbStats.charsLabel)}
          </div>
          <h1 className="text-[26px] font-semibold tracking-[-0.022em] text-ink sm:text-[29px]">
            {t.askHeroTitle(kbName)}
          </h1>
        </div>

        {/* Visual Focal Point: Centered Floating Input Capsule */}
        <div className="mb-5">
          <BottomScopeBar
            activeTab="ask"
            variant="hero"
            docs={docs}
            scopedDocIds={scopedDocIds}
            busy={streaming}
            disabled={docs.length === 0}
            onSubmit={onSubmitHero}
            onStop={streaming ? onStop : undefined}
          />
        </div>

        {/* Two Side-by-Side Pure-White Ceramic Deliverable Shortcut Cards */}
        <div className="mb-6 grid grid-cols-1 gap-3.5 sm:grid-cols-2">
          <button
            type="button"
            onClick={() => onJumpDeliverable("conflict_matrix")}
            className="ceramic-card group flex items-center justify-between gap-3 rounded-[16px] p-4 text-left transition hover:border-accent/30"
          >
            <div className="min-w-0">
              <div className="mb-1 flex items-center gap-2 text-[14px] font-semibold text-ink">
                <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-aligned" />
                <span>{t.tabConflictMatrix}</span>
              </div>
              <div className="truncate text-[12.5px] text-ink-secondary">
                {conflictSummaryCount > 0
                  ? t.shortcutConflictSubReady(conflictSummaryCount)
                  : t.shortcutConflictSubIdle(docs.length)}
              </div>
            </div>
            <ArrowRight className="h-4 w-4 shrink-0 text-ink-muted transition group-hover:translate-x-0.5 group-hover:text-accent" />
          </button>

          <button
            type="button"
            onClick={() => onJumpDeliverable("one_page_brief")}
            className="ceramic-card group flex items-center justify-between gap-3 rounded-[16px] p-4 text-left transition hover:border-accent/30"
          >
            <div className="min-w-0">
              <div className="mb-1 flex items-center gap-2 text-[14px] font-semibold text-ink">
                <FileText className="h-3.5 w-3.5 shrink-0 text-ink-secondary" />
                <span>{t.tabOnePageBrief}</span>
              </div>
              <div className="truncate text-[12.5px] text-ink-secondary">
                {t.shortcutBriefSub(docs.length)}
              </div>
            </div>
            <ArrowRight className="h-4 w-4 shrink-0 text-ink-muted transition group-hover:translate-x-0.5 group-hover:text-accent" />
          </button>
        </div>

        {/* Three Clean Hairline-Separated Natural-Language Starter Questions */}
        <div className="divide-y divide-line/70 border-y border-line/70">
          {starterPrompts.map((p, i) => (
            <button
              key={i}
              type="button"
              onClick={() => onQuickPrompt(p)}
              className="group flex w-full items-center justify-between gap-4 px-1 py-3.5 text-left text-[14px] text-[#1E293B] transition hover:bg-ink/[0.02] hover:text-ink dark:text-[#D4D4D8] dark:hover:bg-white/[0.03] dark:hover:text-[#F4F4F5]"
            >
              <span className="min-w-0 flex-1">{p}</span>
              <ArrowUpRight className="h-4 w-4 shrink-0 text-ink-muted transition group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-accent" />
            </button>
          ))}
        </div>
      </div>
    );
  }

  // ==================== Active Chat State (Unified max-w-[840px] Center Axis) ====================
  return (
    <div className="mx-auto w-full max-w-[840px] space-y-6 px-6 pt-4 pb-2">
      {messages.map((msg, idx) => {
        const isUser = msg.role === "user";
        const isLastStreaming = streaming && idx === messages.length - 1 && !isUser;
        const scope = msg.scope_meta ?? (isLastStreaming ? liveScope : undefined);
        const citMap = new Map((msg.citations ?? []).map((c) => [c.marker, c]));

        if (isUser) {
          return (
            <div key={msg.id} className="flex justify-end">
              <div className="max-w-[85%] rounded-[16px] rounded-tr-[6px] border border-ink/[0.06] bg-subtle px-4 py-2.5 text-[14.5px] leading-[1.6] text-ink dark:border-white/[0.08] dark:bg-[#1C1C20] dark:text-[#F4F4F5]">
                {msg.content}
              </div>
            </div>
          );
        }

        const hasTools = (msg.tool_trace?.length ?? 0) > 0;
        const { notes: foldedNotes, body: cleanBody } = splitRetrievalMonologue(
          msg.content,
          hasTools
        );

        return (
          <article key={msg.id} className="space-y-3">
            {scope && (
              <ScopedBanner
                scopedCount={scope.scoped_docs}
                totalCount={scope.total_docs}
                ftsMS={scope.fts_ms}
                fastPath={scope.fast_path}
                sectionCount={msg.citations?.length || undefined}
                scopedDocIds={scope.scoped_doc_ids}
                scopedDocTitles={scope.scoped_doc_titles}
                docs={docs}
                toolTrace={msg.tool_trace}
                trace={msg.trace}
                extraNotes={foldedNotes}
                running={isLastStreaming && !cleanBody}
                onOpenSources={onOpenSources}
                onPreviewDoc={onPreviewDoc}
              />
            )}

            <div>
              {isLastStreaming && !cleanBody ? (
                <div className="flex items-center gap-2 py-2 text-xs text-ink-secondary">
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                  <span>{activeToolLabel || t.searchingAndDrafting}</span>
                </div>
              ) : (
                <MarkdownView
                  content={cleanBody}
                  citationScopeId={msg.id}
                  activeCitationId={activeCitationId}
                  onCitationClick={(marker, el, instanceId) => {
                    const cit = citMap.get(marker);
                    if (cit) onCitationClick(cit, el, instanceId);
                  }}
                />
              )}
            </div>

            {/* Quiet Utility Footer (Copy + Inline Verified Citation Quick Strip + Latency) */}
            {!isLastStreaming && cleanBody && (
              <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => handleCopyMessage(msg.id, cleanBody)}
                    className="inline-flex items-center gap-1 rounded-md p-1.5 text-ink-muted transition hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
                    title={copiedMsgId === msg.id ? t.copiedAnswerTip : t.copyAnswerTip}
                  >
                    {copiedMsgId === msg.id ? (
                      <Check className="h-3.5 w-3.5 text-aligned" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                  </button>

                  {msg.citations && msg.citations.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1 pl-1">
                      {msg.citations.map((c) => {
                        const instanceId = `footer:${msg.id}:${c.marker}`;
                        const active = activeCitationId === instanceId;
                        return (
                          <button
                            key={c.marker}
                            type="button"
                            data-citation-badge={c.marker}
                            onClick={(e) => onCitationClick(c, e.currentTarget, instanceId)}
                            title={`${c.doc_title} · §${c.section_no} · L${c.start_line}–${c.end_line}`}
                            className={[
                              "inline-flex items-center justify-center rounded-[5px] px-1.5 py-[3px] font-mono text-[10.5px] font-medium leading-none",
                              active ? "cite-pill-active" : "cite-pill",
                            ].join(" ")}
                          >
                            {c.marker}
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>

                {msg.latency_ms > 0 && (
                  <span className="font-mono text-[11px] text-ink-muted">
                    {msg.latency_ms < 1000
                      ? `${msg.latency_ms}ms`
                      : `${(msg.latency_ms / 1000).toFixed(1)}s`}
                  </span>
                )}
              </div>
            )}
          </article>
        );
      })}
      <div ref={bottomRef} />
    </div>
  );
}
