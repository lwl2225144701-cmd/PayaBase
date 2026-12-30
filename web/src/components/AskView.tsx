import { useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  ChevronDown,
  Download,
  FileText,
  Loader2,
  MessageSquarePlus,
  MessageSquareText,
  ShieldCheck,
  Sparkles,
  Trash2,
} from "lucide-react";
import { leafHeading } from "@/lib/snippet";
import type { ChatMessage, Citation, Conversation, DocumentItem, ScopeMeta } from "@/types";
import { MarkdownView } from "./MarkdownView";
import { ScopedBanner } from "./ScopedBanner";

interface AskViewProps {
  kbName: string;
  docs: DocumentItem[];
  conversations: Conversation[];
  activeConvId: string;
  messages: ChatMessage[];
  streaming: boolean;
  liveScope: ScopeMeta | null;
  activeToolLabel: string;
  activeCitationMarker?: string;
  onSelectConv: (convId: string) => void;
  onNewConv: () => void;
  onDeleteConv: (convId: string) => void;
  onQuickPrompt: (prompt: string) => void;
  onCitationClick: (citation: Citation, anchorEl: HTMLElement) => void;
  onOpenSources: () => void;
  onPreviewDoc: (docId: string, docTitle: string) => void;
  onExportConversation: () => void;
}

export function AskView({
  kbName,
  docs,
  conversations,
  activeConvId,
  messages,
  streaming,
  liveScope,
  activeToolLabel,
  activeCitationMarker,
  onSelectConv,
  onNewConv,
  onDeleteConv,
  onQuickPrompt,
  onCitationClick,
  onOpenSources,
  onPreviewDoc,
  onExportConversation,
}: AskViewProps) {
  const [convMenuOpen, setConvMenuOpen] = useState(false);
  const bottomRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages.length, streaming]);

  const activeConv = conversations.find((c) => c.id === activeConvId);

  const starterPrompts = [
    docs[0] ? `总结《${docs[0].title}》的核心条款和关键数据` : `总结「${kbName}」的核心要点`,
    docs.length >= 2
      ? `对比《${docs[0].title}》与《${docs[1].title}》有哪些差异或冲突？`
      : "提取文档中最重要的硬性规则和注意事项",
    "列出当前文档中提到的所有时间期限、上限指标或例外条款",
  ];

  return (
    <div className="flex flex-col">
      {/* Compact Ask Sub-Header */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line/80 px-5 py-3 md:px-7">
        <div className="relative flex items-center gap-2">
          <button
            type="button"
            onClick={() => setConvMenuOpen((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-subtle/50 px-3 py-1.5 text-xs font-semibold text-ink transition hover:border-line-strong hover:bg-subtle"
          >
            <MessageSquareText className="h-3.5 w-3.5 text-accent" />
            <span className="max-w-[220px] truncate">{activeConv?.title || "新问答会话"}</span>
            <ChevronDown className="h-3.5 w-3.5 text-ink-muted" />
          </button>

          {convMenuOpen && (
            <div className="animate-pop-in absolute left-0 top-full z-30 mt-1.5 w-72 rounded-xl border border-line bg-surface p-1.5 shadow-popover">
              <div className="mb-1 flex items-center justify-between px-2 py-1 text-[11px] font-semibold text-ink-muted">
                <span>本库问答记录（{conversations.length}）</span>
                <button
                  type="button"
                  onClick={() => {
                    setConvMenuOpen(false);
                    onNewConv();
                  }}
                  className="text-accent hover:underline"
                >
                  + 新对话
                </button>
              </div>
              <div className="scrollbar-thin max-h-60 space-y-0.5 overflow-y-auto">
                {conversations.length === 0 ? (
                  <div className="py-4 text-center text-xs text-ink-muted">暂无历史对话</div>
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
                          : "text-ink-secondary hover:bg-subtle hover:text-ink"
                      }`}
                    >
                      <span className="truncate">{c.title || "未命名对话"}</span>
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          onDeleteConv(c.id);
                        }}
                        className="rounded p-1 text-ink-muted opacity-0 transition hover:bg-conflict-soft hover:text-conflict group-hover:opacity-100"
                        title="删除会话"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}

          <button
            type="button"
            onClick={onNewConv}
            className="inline-flex items-center gap-1 rounded-xl border border-line bg-surface px-2.5 py-1.5 text-xs font-medium text-ink-secondary transition hover:border-line-strong hover:text-ink"
          >
            <MessageSquarePlus className="h-3.5 w-3.5 text-accent" />
            <span>新对话</span>
          </button>
        </div>

        {messages.length > 0 && (
          <button
            type="button"
            onClick={onExportConversation}
            className="inline-flex items-center gap-1.5 rounded-xl border border-line bg-surface px-3 py-1.5 text-xs font-semibold text-ink transition hover:border-line-strong hover:bg-subtle/60"
          >
            <Download className="h-3.5 w-3.5 text-ink-secondary" />
            <span>Export .md</span>
          </button>
        )}
      </div>

      {/* Messages Area */}
      <div className="p-5 md:p-7">
        {messages.length === 0 ? (
          <div className="mx-auto max-w-2xl py-10 text-center">
            <div className="mx-auto mb-3.5 flex h-11 w-11 items-center justify-center rounded-2xl border border-accent-border bg-accent-soft text-accent">
              <Sparkles className="h-5 w-5" />
            </div>
            <h3 className="text-[17px] font-bold text-ink">向「{kbName}」自由提问</h3>
            <p className="mt-1 text-[13px] text-ink-secondary">
              基于 SQLite FTS5 原文直读作答，支持在底部输入 <code className="rounded bg-subtle px-1 py-0.5 font-mono text-accent">@</code> 限定单篇或多篇文档，回答中点击 <code className="rounded bg-subtle px-1 py-0.5 font-mono text-accent">[Sn]</code> 就地核验原文。
            </p>
            <div className="mt-6 grid gap-2 text-left">
              {starterPrompts.map((p, i) => (
                <button
                  key={i}
                  type="button"
                  onClick={() => onQuickPrompt(p)}
                  className="rounded-xl border border-line bg-subtle/40 px-4 py-2.5 text-[13px] text-ink-secondary transition hover:border-accent-border hover:bg-accent-soft/35 hover:text-ink"
                >
                  {p}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className="mx-auto max-w-3xl space-y-6">
            {messages.map((msg, idx) => {
              const isUser = msg.role === "user";
              const isLastStreaming = streaming && idx === messages.length - 1 && !isUser;
              const scope = msg.scope_meta ?? (isLastStreaming ? liveScope : undefined);
              const citMap = new Map((msg.citations ?? []).map((c) => [c.marker, c]));

              if (isUser) {
                return (
                  <div key={msg.id} className="flex justify-end">
                    <div className="max-w-[82%] rounded-2xl rounded-tr-sm bg-accent px-4 py-2.5 text-[14px] leading-relaxed text-accent-fg shadow-card">
                      {msg.content}
                    </div>
                  </div>
                );
              }

              return (
                <div key={msg.id} className="space-y-2.5">
                  {scope && (
                    <ScopedBanner
                      scopedCount={scope.scoped_docs}
                      totalCount={scope.total_docs}
                      ftsMS={scope.fts_ms}
                      fastPath={scope.fast_path}
                      scopedDocIds={scope.scoped_doc_ids}
                      scopedDocTitles={scope.scoped_doc_titles}
                      docs={docs}
                      toolTrace={msg.tool_trace}
                      trace={msg.trace}
                      running={isLastStreaming && !msg.content}
                      onOpenSources={onOpenSources}
                      onPreviewDoc={onPreviewDoc}
                    />
                  )}

                  <div className="rounded-2xl border border-line/90 bg-subtle/25 px-5 py-4">
                    {isLastStreaming && !msg.content ? (
                      <div className="flex items-center gap-2 text-xs text-ink-secondary">
                        <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                        <span>{activeToolLabel || "正在检索原文并组织回答..."}</span>
                      </div>
                    ) : (
                      <MarkdownView
                        content={msg.content}
                        activeCitationMarker={activeCitationMarker}
                        onCitationClick={(marker, el) => {
                          const cit = citMap.get(marker);
                          if (cit) onCitationClick(cit, el);
                        }}
                      />
                    )}

                    {/* Grouped Verified Sources List */}
                    {msg.citations && msg.citations.length > 0 && (() => {
                      const grouped: { docId: string; docTitle: string; items: Citation[] }[] = [];
                      const byDoc = new Map<string, { docId: string; docTitle: string; items: Citation[] }>();
                      for (const c of msg.citations) {
                        let g = byDoc.get(c.doc_id);
                        if (!g) {
                          g = { docId: c.doc_id, docTitle: c.doc_title, items: [] };
                          byDoc.set(c.doc_id, g);
                          grouped.push(g);
                        }
                        g.items.push(c);
                      }

                      return (
                        <div className="mt-4 border-t border-line/70 pt-3">
                          <div className="mb-2 flex items-center justify-between gap-2 text-[11.5px] text-ink-muted">
                            <span className="inline-flex items-center gap-1.5 font-medium text-ink-secondary">
                              <ShieldCheck className="h-3.5 w-3.5 text-aligned" />
                              <span>已核验出处</span>
                              <span className="text-ink-muted font-normal">
                                · {grouped.length} 篇文档 · {msg.citations.length} 处引用
                              </span>
                            </span>
                            {msg.latency_ms > 0 && (
                              <span className="font-mono text-[11px] text-ink-muted">
                                {msg.latency_ms < 1000
                                  ? `${msg.latency_ms}ms`
                                  : `${(msg.latency_ms / 1000).toFixed(1)}s`}
                              </span>
                            )}
                          </div>

                          <div className="divide-y divide-line/60 overflow-hidden rounded-xl border border-line/80 bg-surface">
                            {grouped.map((g) => (
                              <div
                                key={g.docId}
                                className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 px-3 py-2 transition hover:bg-subtle/40"
                              >
                                <button
                                  type="button"
                                  onClick={() => onPreviewDoc(g.docId, g.docTitle)}
                                  className="group/doc flex min-w-0 flex-1 items-center gap-2 text-left"
                                  title={`全文预览《${g.docTitle}》`}
                                >
                                  <FileText className="h-3.5 w-3.5 shrink-0 text-ink-muted transition group-hover/doc:text-accent" />
                                  <span className="truncate text-[12.5px] font-medium text-ink transition group-hover/doc:text-accent">
                                    {g.docTitle}
                                  </span>
                                  <ArrowUpRight className="h-3 w-3 shrink-0 text-ink-muted opacity-0 transition group-hover/doc:opacity-100 group-hover/doc:text-accent" />
                                </button>

                                <div className="flex flex-wrap items-center gap-1">
                                  {g.items.map((c) => {
                                    const active = activeCitationMarker === c.marker;
                                    const secTitle = leafHeading(c.heading);
                                    return (
                                      <button
                                        key={c.marker}
                                        type="button"
                                        data-citation-badge={c.marker}
                                        onClick={(e) => onCitationClick(c, e.currentTarget)}
                                        title={
                                          secTitle
                                            ? `${secTitle} · §${c.section_no} · L${c.start_line}–${c.end_line}`
                                            : `§${c.section_no} · L${c.start_line}–${c.end_line}`
                                        }
                                        className={[
                                          "inline-flex items-center rounded-md px-1.5 py-0.5 font-mono text-[11px] font-semibold transition",
                                          active
                                            ? "bg-accent text-accent-fg"
                                            : "bg-accent-soft text-accent hover:bg-accent hover:text-accent-fg",
                                        ].join(" ")}
                                      >
                                        [{c.marker}]
                                      </button>
                                    );
                                  })}
                                </div>
                              </div>
                            ))}
                          </div>
                        </div>
                      );
                    })()}
                  </div>
                </div>
              );
            })}
            <div ref={bottomRef} />
          </div>
        )}
      </div>
    </div>
  );
}
