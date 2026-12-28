import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  AlertTriangle,
  BookMarked,
  Bot,
  Check,
  Copy,
  Library,
  MessageSquarePlus,
  Send,
  Sparkles,
  Square,
  Trash2,
  User,
} from "lucide-react";
import { api } from "@/lib/api";
import { formatChars, formatTime } from "@/lib/format";
import type {
  ChatMessage,
  Citation,
  Conversation,
  KnowledgeBase,
  ModelView,
  ToolTraceItem,
} from "@/types";
import { MarkdownView } from "@/components/MarkdownView";
import { useToast } from "@/components/Toast";
import { ToolTraceCard } from "@/components/chat/ToolTraceCard";
import { CitationDrawer } from "@/components/chat/CitationDrawer";

export function ChatPage() {
  const { toast } = useToast();
  const [searchParams, setSearchParams] = useSearchParams();

  const [kbs, setKBs] = useState<KnowledgeBase[]>([]);
  const [models, setModels] = useState<ModelView[]>([]);
  const [conversations, setConversations] = useState<Conversation[]>([]);

  const [activeConvId, setActiveConvId] = useState<string>("");
  const [selectedKBId, setSelectedKBId] = useState<string>("");
  const [selectedModelId, setSelectedModelId] = useState<string>("");
  const [messages, setMessages] = useState<ChatMessage[]>([]);

  const [input, setInput] = useState("");
  const [streaming, setStreaming] = useState(false);
  const [activeTool, setActiveTool] = useState<{ tool: string; args: string } | null>(null);
  const [activeCitation, setActiveCitation] = useState<Citation | null>(null);
  const [copiedMsgId, setCopiedMsgId] = useState<string>("");
  const [loadingInit, setLoadingInit] = useState(true);

  const abortRef = useRef<AbortController | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);

  const scrollToBottom = useCallback(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, []);

  const loadBootstrap = useCallback(async () => {
    setLoadingInit(true);
    try {
      const [kbList, modelList, convList] = await Promise.all([
        api.listKBs(),
        api.listModels(),
        api.listConversations(),
      ]);
      setKBs(kbList);
      setModels(modelList);
      setConversations(convList);

      const defaultModel = modelList.find((m) => m.is_default) ?? modelList[0];
      if (defaultModel) {
        setSelectedModelId((prev) => prev || defaultModel.id);
      }

      // If navigated from /kb via ?kb=<id>, start a fresh conversation bound to that KB!
      const requestedKB = searchParams.get("kb") ?? "";
      if (requestedKB && kbList.some((k) => k.id === requestedKB)) {
        setActiveConvId("");
        setMessages([]);
        setSelectedKBId(requestedKB);
        setSearchParams({}, { replace: true });
      } else if (convList.length > 0) {
        const first = convList[0];
        setActiveConvId(first.id);
        setSelectedKBId(first.kb_id || (kbList[0]?.id ?? ""));
        if (first.model_id) setSelectedModelId(first.model_id);
        const detail = await api.getConversation(first.id);
        setMessages(detail.messages);
      } else if (kbList.length > 0) {
        setSelectedKBId(kbList[0].id);
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "初始化数据失败", "error");
    } finally {
      setLoadingInit(false);
    }
  }, [searchParams, setSearchParams, toast]);

  useEffect(() => {
    void loadBootstrap();
    return () => {
      abortRef.current?.abort();
    };
  }, [loadBootstrap]);

  useEffect(() => {
    scrollToBottom();
  }, [messages, activeTool, scrollToBottom]);

  const handleSelectConversation = async (conv: Conversation) => {
    if (streaming) {
      abortRef.current?.abort();
      setStreaming(false);
    }
    setActiveConvId(conv.id);
    setSelectedKBId(conv.kb_id || "");
    if (conv.model_id) setSelectedModelId(conv.model_id);
    setActiveCitation(null);
    try {
      const detail = await api.getConversation(conv.id);
      setMessages(detail.messages);
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载会话失败", "error");
    }
  };

  const handleNewConversation = () => {
    if (streaming) {
      abortRef.current?.abort();
      setStreaming(false);
    }
    setActiveConvId("");
    setMessages([]);
    setActiveCitation(null);
    setActiveTool(null);
  };

  const handleDeleteConversation = async (convId: string, e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      await api.deleteConversation(convId);
      setConversations((prev) => prev.filter((c) => c.id !== convId));
      if (activeConvId === convId) {
        setActiveConvId("");
        setMessages([]);
        setActiveCitation(null);
      }
      toast("会话已删除", "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除会话失败", "error");
    }
  };

  const handleKBChange = async (newKBId: string) => {
    setSelectedKBId(newKBId);
    setActiveCitation(null);
    if (activeConvId) {
      try {
        const updated = await api.updateConversation(activeConvId, { kb_id: newKBId });
        setConversations((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      } catch {
        // non-fatal
      }
    }
  };

  const handleModelChange = async (newModelId: string) => {
    setSelectedModelId(newModelId);
    if (activeConvId) {
      try {
        const updated = await api.updateConversation(activeConvId, { model_id: newModelId });
        setConversations((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      } catch {
        // non-fatal
      }
    }
  };

  const handleStop = () => {
    abortRef.current?.abort();
  };

  const handleSend = async () => {
    const text = input.trim();
    if (!text || streaming) return;
    if (models.length === 0) {
      toast("请先在「模型设置」页添加一个模型，或启动本地 Ollama", "error");
      return;
    }

    setInput("");
    setStreaming(true);
    setActiveTool(null);
    setActiveCitation(null);

    let convId = activeConvId;
    try {
      if (!convId) {
        const created = await api.createConversation({
          title: "新对话",
          kb_id: selectedKBId,
          model_id: selectedModelId,
        });
        convId = created.id;
        setActiveConvId(created.id);
        setConversations((prev) => [created, ...prev]);
      }
    } catch (err) {
      setStreaming(false);
      toast(err instanceof Error ? err.message : "创建会话失败", "error");
      return;
    }

    const tempUserId = `u-${Date.now()}`;
    const tempAsstId = `a-${Date.now()}`;
    const nowIso = new Date().toISOString();

    setMessages((prev) => [
      ...prev,
      {
        id: tempUserId,
        conversation_id: convId,
        role: "user",
        content: text,
        tool_trace: [],
        citations: [],
        latency_ms: 0,
        created_at: nowIso,
      },
      {
        id: tempAsstId,
        conversation_id: convId,
        role: "assistant",
        content: "",
        tool_trace: [],
        citations: [],
        latency_ms: 0,
        created_at: nowIso,
      },
    ]);

    const controller = new AbortController();
    abortRef.current = controller;

    const updateAssistant = (updater: (msg: ChatMessage) => ChatMessage) => {
      setMessages((prev) => prev.map((m) => (m.id === tempAsstId ? updater(m) : m)));
    };

    try {
      await api.streamChat(
        convId,
        {
          message: text,
          kb_id: selectedKBId || "none",
          model_id: selectedModelId,
        },
        {
          onToolStart: (tool, args) => {
            setActiveTool({ tool, args });
          },
          onToolEnd: (item: ToolTraceItem) => {
            setActiveTool(null);
            updateAssistant((m) => ({ ...m, tool_trace: [...m.tool_trace, item] }));
          },
          onDelta: (delta) => {
            updateAssistant((m) => ({ ...m, content: m.content + delta }));
          },
          onCitations: (citations) => {
            updateAssistant((m) => ({ ...m, citations }));
          },
          onDone: (meta) => {
            updateAssistant((m) => ({
              ...m,
              id: meta.message_id || m.id,
              latency_ms: meta.latency_ms,
              fast_path: meta.fast_path,
            }));
          },
          onError: (errMsg) => {
            updateAssistant((m) => ({
              ...m,
              content: m.content ? `${m.content}\n\n> 错误：${errMsg}` : `生成失败：${errMsg}`,
            }));
            toast(errMsg, "error");
          },
        },
        controller.signal
      );

      const latestConvs = await api.listConversations();
      setConversations(latestConvs);
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") {
        toast("已停止生成", "info");
      } else {
        const msg = err instanceof Error ? err.message : "发送失败";
        updateAssistant((m) => ({
          ...m,
          content: m.content || `请求失败：${msg}`,
        }));
        toast(msg, "error");
      }
    } finally {
      setStreaming(false);
      setActiveTool(null);
      abortRef.current = null;
    }
  };

  const handleCitationMarkerClick = (msg: ChatMessage, marker: string) => {
    const found = msg.citations.find((c) => c.marker === marker);
    if (found) {
      setActiveCitation(found);
    }
  };

  const handleCopyMessage = (msg: ChatMessage) => {
    void navigator.clipboard?.writeText(msg.content);
    setCopiedMsgId(msg.id);
    window.setTimeout(() => setCopiedMsgId(""), 1500);
  };

  const activeKB = kbs.find((k) => k.id === selectedKBId);

  return (
    <div className="flex h-full min-h-0 bg-surface">
      {/* Left Conversation Sidebar */}
      <aside className="hidden w-60 shrink-0 flex-col border-r border-line bg-subtle/30 lg:flex">
        <div className="border-b border-line p-3">
          <button
            type="button"
            onClick={handleNewConversation}
            className="flex w-full items-center justify-center gap-2 rounded-xl bg-accent px-3 py-2.5 text-sm font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover"
          >
            <MessageSquarePlus className="h-4 w-4" />
            <span>新建对话</span>
          </button>
        </div>

        <div className="scrollbar-thin flex-1 space-y-1 overflow-y-auto p-2">
          {conversations.length === 0 ? (
            <div className="px-3 py-10 text-center text-xs text-ink-muted">暂无历史对话</div>
          ) : (
            conversations.map((conv) => {
              const active = conv.id === activeConvId;
              return (
                <div
                  key={conv.id}
                  onClick={() => void handleSelectConversation(conv)}
                  className={[
                    "group relative flex cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2 text-sm transition",
                    active
                      ? "bg-elevated text-ink shadow-card ring-1 ring-accent-border/70"
                      : "text-ink-secondary hover:bg-elevated/70 hover:text-ink",
                  ].join(" ")}
                >
                  {active && (
                    <span className="absolute left-0 top-2.5 bottom-2.5 w-1 rounded-r-full bg-accent" />
                  )}
                  <div className="min-w-0 flex-1 pl-0.5">
                    <div className="truncate font-medium">{conv.title || "新对话"}</div>
                    <div className="text-[11px] text-ink-muted">{formatTime(conv.updated_at)}</div>
                  </div>
                  <button
                    type="button"
                    onClick={(e) => void handleDeleteConversation(conv.id, e)}
                    className="rounded-lg p-1 text-ink-muted opacity-0 transition hover:bg-danger-soft hover:text-danger group-hover:opacity-100"
                    title="删除会话"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              );
            })
          )}
        </div>
      </aside>

      {/* Main Chat Column */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Toolbar */}
        <header className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/90 px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleNewConversation}
              className="inline-flex items-center gap-1 rounded-xl border border-line bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink-secondary hover:text-ink lg:hidden"
            >
              <MessageSquarePlus className="h-3.5 w-3.5" />
              <span>新对话</span>
            </button>

            {/* KB Selector */}
            <div className="flex items-center gap-1.5 rounded-xl border border-line bg-elevated px-3 py-1.5 text-xs shadow-2xs">
              <Library className="h-3.5 w-3.5 text-accent" />
              <select
                value={selectedKBId}
                onChange={(e) => void handleKBChange(e.target.value)}
                className="max-w-[210px] bg-transparent font-medium text-ink outline-none"
                aria-label="选择知识库"
              >
                <option value="">不关联知识库（通用问答）</option>
                {kbs.map((kb) => (
                  <option key={kb.id} value={kb.id}>
                    {kb.name}（{kb.doc_count} 篇 · {formatChars(kb.total_chars)}）
                  </option>
                ))}
              </select>
            </div>

            {/* Model Selector */}
            {models.length > 0 ? (
              <div className="flex items-center gap-1.5 rounded-xl border border-line bg-elevated px-3 py-1.5 text-xs shadow-2xs">
                <Sparkles className="h-3.5 w-3.5 text-accent" />
                <select
                  value={selectedModelId}
                  onChange={(e) => void handleModelChange(e.target.value)}
                  className="max-w-[210px] bg-transparent font-medium text-ink outline-none"
                  aria-label="选择模型"
                >
                  {models.map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.label}
                      {m.is_default ? "（默认）" : ""}
                    </option>
                  ))}
                </select>
              </div>
            ) : !loadingInit ? (
              <Link
                to="/settings"
                className="inline-flex items-center gap-1.5 rounded-xl border border-warn-border bg-warn-soft px-3 py-1.5 text-xs font-medium text-warn transition hover:opacity-90"
              >
                <AlertTriangle className="h-3.5 w-3.5" />
                <span>尚未配置模型 · 去设置 →</span>
              </Link>
            ) : null}
          </div>

          {activeKB && (
            <Link
              to={`/kb/${activeKB.id}`}
              className="hidden text-xs font-medium text-ink-secondary transition hover:text-accent sm:inline"
            >
              翻阅「{activeKB.name}」 →
            </Link>
          )}
        </header>

        {/* Messages Viewport */}
        <div className="scrollbar-thin flex-1 overflow-y-auto bg-canvas/25 px-4 py-6 md:px-8">
          {messages.length === 0 ? (
            <div className="mx-auto flex h-full max-w-xl flex-col items-center justify-center text-center">
              <div className="brand-badge mb-4 flex h-13 w-13 items-center justify-center rounded-2xl text-accent-fg shadow-card">
                <BookMarked className="h-6 w-6" />
              </div>
              <h1 className="text-xl font-bold tracking-tight text-ink">
                {activeKB ? `围绕「${activeKB.name}」提问` : "开始与你的知识书房对话"}
              </h1>
              <p className="mt-2 text-sm leading-relaxed text-ink-secondary">
                无需切碎文档与维护向量库。小库自动全文直注秒回，大库由 Agent 按目录与 FTS5
                翻阅原文章节，并附上可逐条核验的引用角标。
              </p>

              <div className="mt-6 flex flex-wrap justify-center gap-2.5">
                {kbs.length === 0 && (
                  <Link
                    to="/kb"
                    className="rounded-xl border border-accent-border bg-accent-soft px-4 py-2 text-xs font-semibold text-accent transition hover:bg-accent hover:text-accent-fg"
                  >
                    1. 创建知识库并导入文档
                  </Link>
                )}
                {models.length === 0 && (
                  <Link
                    to="/settings"
                    className="rounded-xl border border-line-strong bg-elevated px-4 py-2 text-xs font-semibold text-ink transition hover:border-accent hover:text-accent"
                  >
                    配置模型 API / 连接本地 Ollama
                  </Link>
                )}
                {activeKB && activeKB.doc_count > 0 && (
                  <>
                    <button
                      type="button"
                      onClick={() => setInput("帮我梳理一下当前知识库里收录了哪些核心主题与要点？")}
                      className="rounded-xl border border-line bg-elevated px-3.5 py-2 text-xs text-ink-secondary shadow-2xs transition hover:border-accent-border hover:text-accent"
                    >
                      梳理当前知识库核心脉络
                    </button>
                    <button
                      type="button"
                      onClick={() => setInput("知识库中关于流程、标准或数据有哪些明确条款？")}
                      className="rounded-xl border border-line bg-elevated px-3.5 py-2 text-xs text-ink-secondary shadow-2xs transition hover:border-accent-border hover:text-accent"
                    >
                      查找明确规则与数据依据
                    </button>
                  </>
                )}
              </div>
            </div>
          ) : (
            <div className="mx-auto max-w-3xl space-y-5">
              {messages.map((msg, index) => {
                const isLast = index === messages.length - 1;
                const isStreamingThis = streaming && isLast && msg.role === "assistant";

                if (msg.role === "user") {
                  return (
                    <div key={msg.id} className="flex justify-end gap-2.5">
                      <div className="max-w-[82%] whitespace-pre-wrap rounded-2xl rounded-tr-sm bg-accent px-4 py-2.5 text-sm leading-relaxed text-accent-fg shadow-card">
                        {msg.content}
                      </div>
                      <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-line bg-elevated text-ink-secondary">
                        <User className="h-4 w-4" />
                      </div>
                    </div>
                  );
                }

                return (
                  <div key={msg.id} className="flex items-start gap-2.5">
                    <div className="brand-badge flex h-8 w-8 shrink-0 items-center justify-center rounded-xl text-accent-fg shadow-card">
                      <Bot className="h-4 w-4" />
                    </div>
                    <div className="min-w-0 flex-1 rounded-2xl rounded-tl-sm border border-line bg-elevated px-5 py-4 shadow-card">
                      <ToolTraceCard
                        traces={msg.tool_trace}
                        activeTool={isStreamingThis ? activeTool : null}
                        fastPath={msg.fast_path}
                      />

                      {msg.content ? (
                        <MarkdownView
                          content={msg.content}
                          onCitationClick={(marker) => handleCitationMarkerClick(msg, marker)}
                        />
                      ) : isStreamingThis ? (
                        <div className="flex items-center gap-2 py-1 text-sm text-ink-muted">
                          <span className="inline-block h-2 w-2 animate-pulse rounded-full bg-accent" />
                          <span>正在思考...</span>
                        </div>
                      ) : null}

                      {/* Citations bar */}
                      {msg.citations.length > 0 && (
                        <div className="mt-3.5 flex flex-wrap items-center gap-1.5 border-t border-line/80 pt-3">
                          <span className="text-[11px] font-medium text-ink-muted">引用章节：</span>
                          {msg.citations.map((cit) => {
                            const selected =
                              activeCitation?.marker === cit.marker &&
                              activeCitation?.doc_id === cit.doc_id;
                            return (
                              <button
                                key={cit.marker}
                                type="button"
                                onClick={() => setActiveCitation(cit)}
                                className={[
                                  "inline-flex max-w-[240px] items-center gap-1 rounded-lg border px-2 py-0.5 text-[11px] transition",
                                  selected
                                    ? "border-accent bg-accent-soft font-medium text-accent"
                                    : "border-line bg-subtle/60 text-ink-secondary hover:border-accent-border hover:text-accent",
                                ].join(" ")}
                                title={`${cit.doc_title} > ${cit.heading}`}
                              >
                                <span className="font-mono font-semibold text-accent">
                                  {cit.marker}
                                </span>
                                <span className="truncate">{cit.doc_title}</span>
                              </button>
                            );
                          })}
                        </div>
                      )}

                      {/* Footer metadata */}
                      {!isStreamingThis && msg.content && (
                        <div className="mt-2.5 flex items-center justify-between text-[11px] text-ink-muted">
                          <span>
                            {msg.latency_ms > 0
                              ? `耗时 ${(msg.latency_ms / 1000).toFixed(2)}s`
                              : formatTime(msg.created_at)}
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopyMessage(msg)}
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 hover:bg-subtle hover:text-ink"
                          >
                            {copiedMsgId === msg.id ? (
                              <>
                                <Check className="h-3 w-3 text-ok" />
                                <span>已复制</span>
                              </>
                            ) : (
                              <>
                                <Copy className="h-3 w-3" />
                                <span>复制</span>
                              </>
                            )}
                          </button>
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
              <div ref={bottomRef} />
            </div>
          )}
        </div>

        {/* Bottom Composer */}
        <div className="border-t border-line bg-surface px-4 py-3.5 md:px-8">
          <div className="mx-auto flex max-w-3xl items-end gap-2 rounded-2xl border border-line-strong bg-elevated p-2 shadow-card transition focus-within:border-accent">
            <textarea
              rows={1}
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void handleSend();
                }
              }}
              placeholder={
                activeKB
                  ? `向「${activeKB.name}」提问...（Enter 发送，Shift+Enter 换行）`
                  : "输入问题...（Enter 发送，Shift+Enter 换行）"
              }
              className="max-h-40 min-h-[40px] flex-1 resize-none bg-transparent px-2.5 py-2 text-sm text-ink outline-none placeholder:text-ink-muted"
            />
            {streaming ? (
              <button
                type="button"
                onClick={handleStop}
                className="flex h-9 shrink-0 items-center gap-1.5 rounded-xl bg-danger px-3.5 text-xs font-semibold text-white shadow-2xs transition hover:opacity-90"
              >
                <Square className="h-3.5 w-3.5 fill-current" />
                <span>停止</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleSend()}
                disabled={!input.trim()}
                className="flex h-9 shrink-0 items-center gap-1.5 rounded-xl bg-accent px-4 text-xs font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:cursor-not-allowed disabled:opacity-40"
              >
                <Send className="h-3.5 w-3.5" />
                <span>发送</span>
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Right Citation Inspection Drawer */}
      <CitationDrawer
        kbId={selectedKBId}
        citation={activeCitation}
        onClose={() => setActiveCitation(null)}
      />
    </div>
  );
}
