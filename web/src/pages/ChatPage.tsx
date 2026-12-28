import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import {
  AlertTriangle,
  Bot,
  Check,
  Copy,
  Database,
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

      if (convList.length > 0) {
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
  }, [toast]);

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

      // Refresh conversation list to pick up auto-generated title & updated_at order.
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
    <div className="flex h-full min-h-0">
      {/* Left Conversation Sidebar */}
      <aside className="hidden w-60 shrink-0 flex-col border-r border-slate-200/80 bg-slate-50/50 lg:flex">
        <div className="border-b border-slate-200/70 p-3">
          <button
            type="button"
            onClick={handleNewConversation}
            className="flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 px-3 py-2 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700"
          >
            <MessageSquarePlus className="h-4 w-4" />
            <span>新对话</span>
          </button>
        </div>

        <div className="scrollbar-thin flex-1 space-y-1 overflow-y-auto p-2">
          {conversations.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-slate-400">暂无历史会话</div>
          ) : (
            conversations.map((conv) => {
              const active = conv.id === activeConvId;
              return (
                <div
                  key={conv.id}
                  onClick={() => void handleSelectConversation(conv)}
                  className={[
                    "group flex cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-sm transition",
                    active
                      ? "bg-white text-slate-900 shadow-xs ring-1 ring-slate-200/80"
                      : "text-slate-600 hover:bg-white/70 hover:text-slate-900",
                  ].join(" ")}
                >
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">{conv.title || "新对话"}</div>
                    <div className="text-[11px] text-slate-400">{formatTime(conv.updated_at)}</div>
                  </div>
                  <button
                    type="button"
                    onClick={(e) => void handleDeleteConversation(conv.id, e)}
                    className="rounded p-1 text-slate-400 opacity-0 transition hover:bg-red-50 hover:text-red-600 group-hover:opacity-100"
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
        <header className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200/80 bg-white/70 px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleNewConversation}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 lg:hidden"
            >
              <MessageSquarePlus className="h-3.5 w-3.5" />
              <span>新对话</span>
            </button>

            {/* KB Selector */}
            <div className="flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs">
              <Database className="h-3.5 w-3.5 text-indigo-600" />
              <select
                value={selectedKBId}
                onChange={(e) => void handleKBChange(e.target.value)}
                className="max-w-[180px] bg-transparent font-medium text-slate-800 outline-none"
                aria-label="选择知识库"
              >
                <option value="">不关联知识库（通用对话）</option>
                {kbs.map((kb) => (
                  <option key={kb.id} value={kb.id}>
                    {kb.name}（{kb.doc_count} 篇 · {formatChars(kb.total_chars)}）
                  </option>
                ))}
              </select>
            </div>

            {/* Model Selector */}
            {models.length > 0 ? (
              <div className="flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs">
                <Sparkles className="h-3.5 w-3.5 text-purple-600" />
                <select
                  value={selectedModelId}
                  onChange={(e) => void handleModelChange(e.target.value)}
                  className="max-w-[200px] bg-transparent font-medium text-slate-800 outline-none"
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
                className="inline-flex items-center gap-1.5 rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-xs font-medium text-amber-800 transition hover:bg-amber-100"
              >
                <AlertTriangle className="h-3.5 w-3.5" />
                <span>尚未配置模型 · 去设置 →</span>
              </Link>
            ) : null}
          </div>

          {activeKB && (
            <Link
              to={`/kb/${activeKB.id}`}
              className="hidden text-xs text-slate-500 transition hover:text-indigo-600 sm:inline"
            >
              管理当前知识库 →
            </Link>
          )}
        </header>

        {/* Messages Viewport */}
        <div className="scrollbar-thin flex-1 overflow-y-auto px-4 py-6 md:px-8">
          {messages.length === 0 ? (
            <div className="mx-auto flex h-full max-w-xl flex-col items-center justify-center text-center">
              <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-[linear-gradient(135deg,#2563eb,#9333ea)] text-white shadow-md">
                <Sparkles className="h-6 w-6" />
              </div>
              <h1 className="text-xl font-semibold text-slate-900">开始与你的知识库对话</h1>
              <p className="mt-2 text-sm leading-relaxed text-slate-500">
                上传 Markdown / TXT / DOCX / PDF 即传即搜。小库自动全量直注，大库由 Agent 通过目录与
                FTS5 精准翻阅原文并附带可核验角标引用。
              </p>

              <div className="mt-6 flex flex-wrap justify-center gap-2">
                {kbs.length === 0 && (
                  <Link
                    to="/kb"
                    className="rounded-lg border border-indigo-200 bg-indigo-50 px-3.5 py-2 text-xs font-medium text-indigo-700 hover:bg-indigo-100"
                  >
                    1. 创建知识库并上传文档
                  </Link>
                )}
                {models.length === 0 && (
                  <Link
                    to="/settings"
                    className="rounded-lg border border-purple-200 bg-purple-50 px-3.5 py-2 text-xs font-medium text-purple-700 hover:bg-purple-100"
                  >
                    配置模型 API / 连接本地 Ollama
                  </Link>
                )}
                {activeKB && activeKB.doc_count > 0 && (
                  <>
                    <button
                      type="button"
                      onClick={() => setInput("帮我梳理一下当前知识库里有哪些核心文档与要点？")}
                      className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-600 transition hover:border-indigo-300 hover:text-indigo-700"
                    >
                      梳理当前知识库核心要点
                    </button>
                    <button
                      type="button"
                      onClick={() => setInput("知识库中关于流程、标准或上限有哪些明确规定？")}
                      className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-600 transition hover:border-indigo-300 hover:text-indigo-700"
                    >
                      查找明确规则与数据条款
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
                      <div className="max-w-[82%] rounded-2xl rounded-tr-sm bg-indigo-600 px-4 py-2.5 text-sm leading-relaxed text-white shadow-xs whitespace-pre-wrap">
                        {msg.content}
                      </div>
                      <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-slate-200 text-slate-600">
                        <User className="h-4 w-4" />
                      </div>
                    </div>
                  );
                }

                return (
                  <div key={msg.id} className="flex items-start gap-2.5">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[linear-gradient(135deg,#2563eb,#9333ea)] text-white shadow-xs">
                      <Bot className="h-4 w-4" />
                    </div>
                    <div className="min-w-0 flex-1 rounded-2xl rounded-tl-sm border border-slate-200/80 bg-white px-4 py-3 shadow-xs">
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
                        <div className="flex items-center gap-2 py-1 text-sm text-slate-400">
                          <span className="inline-block h-2 w-2 animate-pulse rounded-full bg-indigo-500" />
                          <span>正在思考...</span>
                        </div>
                      ) : null}

                      {/* Citations bar */}
                      {msg.citations.length > 0 && (
                        <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t border-slate-100 pt-2.5">
                          <span className="text-[11px] font-medium text-slate-400">引用来源：</span>
                          {msg.citations.map((cit) => (
                            <button
                              key={cit.marker}
                              type="button"
                              onClick={() => setActiveCitation(cit)}
                              className={[
                                "inline-flex max-w-[240px] items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition",
                                activeCitation?.marker === cit.marker &&
                                activeCitation?.doc_id === cit.doc_id
                                  ? "border-indigo-400 bg-indigo-50 text-indigo-800"
                                  : "border-slate-200 bg-slate-50 text-slate-700 hover:border-indigo-300 hover:bg-indigo-50/50",
                              ].join(" ")}
                              title={`${cit.doc_title} > ${cit.heading}`}
                            >
                              <span className="font-mono font-semibold text-indigo-600">
                                {cit.marker}
                              </span>
                              <span className="truncate">{cit.doc_title}</span>
                            </button>
                          ))}
                        </div>
                      )}

                      {/* Footer metadata */}
                      {!isStreamingThis && msg.content && (
                        <div className="mt-2 flex items-center justify-between text-[11px] text-slate-400">
                          <span>
                            {msg.latency_ms > 0 ? `耗时 ${(msg.latency_ms / 1000).toFixed(2)}s` : formatTime(msg.created_at)}
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopyMessage(msg)}
                            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-slate-100 hover:text-slate-600"
                          >
                            {copiedMsgId === msg.id ? (
                              <>
                                <Check className="h-3 w-3 text-emerald-600" />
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
        <div className="border-t border-slate-200/80 bg-white/80 px-4 py-3 md:px-8">
          <div className="mx-auto flex max-w-3xl items-end gap-2 rounded-xl border border-slate-200 bg-white p-2 shadow-xs focus-within:border-indigo-400 focus-within:ring-2 focus-within:ring-indigo-100">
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
              className="max-h-40 min-h-[40px] flex-1 resize-none bg-transparent px-2 py-2 text-sm text-slate-800 outline-none placeholder:text-slate-400"
            />
            {streaming ? (
              <button
                type="button"
                onClick={handleStop}
                className="flex h-9 shrink-0 items-center gap-1.5 rounded-lg bg-red-500 px-3 text-xs font-medium text-white shadow-xs transition hover:bg-red-600"
              >
                <Square className="h-3.5 w-3.5 fill-current" />
                <span>停止</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleSend()}
                disabled={!input.trim()}
                className="flex h-9 shrink-0 items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-700 disabled:cursor-not-allowed disabled:opacity-40"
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
