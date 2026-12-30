import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import {
  Activity,
  Check,
  ChevronDown,
  Download,
  FileText,
  Folder,
  FolderPlus,
  Layers,
  ListChecks,
  Loader2,
  MessageSquareText,
  Moon,
  Pencil,
  Plus,
  Settings,
  Sun,
  Table2,
  Trash2,
  Upload,
} from "lucide-react";
import { api } from "@/lib/api";
import { useTheme } from "@/lib/theme";
import type {
  ChatMessage,
  Citation,
  Conversation,
  Deliverable,
  DeliverableKind,
  DocumentItem,
  KnowledgeBase,
  ModelView,
  ScopeMeta,
  StudioTab,
} from "@/types";
import { AskView } from "@/components/AskView";
import { BottomScopeBar } from "@/components/BottomScopeBar";
import { BrandLogo } from "@/components/BrandLogo";
import { CitationPopover, type ActiveCitationAnchor } from "@/components/CitationPopover";
import { DeliverablePanel } from "@/components/DeliverableViews";
import { SectionReaderDrawer, type SectionReaderTarget } from "@/components/SectionReaderDrawer";
import { SettingsModal } from "@/components/SettingsModal";
import { SourcesDrawer } from "@/components/SourcesDrawer";
import { useToast } from "@/components/Toast";

const LAST_KB_KEY = "payabase_last_kb_id";

const STUDIO_TABS: { id: StudioTab; label: string; icon: typeof Table2 }[] = [
  { id: "conflict_matrix", label: "Conflict Matrix", icon: Table2 },
  { id: "key_rules", label: "Key Rules", icon: ListChecks },
  { id: "one_page_brief", label: "One-Page Brief", icon: FileText },
  { id: "flashcards", label: "Flashcards", icon: Layers },
  { id: "ask", label: "Ask", icon: MessageSquareText },
];

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

function downloadMarkdownFile(filename: string, content: string) {
  const safeName = filename.replace(/[/\\?%*:|"<>]/g, "_");
  const blob = new Blob([content], { type: "text/markdown;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = safeName.endsWith(".md") ? safeName : `${safeName}.md`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

async function withConversationTraces(convId: string, messages: ChatMessage[]): Promise<ChatMessage[]> {
  try {
    const res = await api.listTraces({ conversation_id: convId, limit: 200 });
    const byMessage = new Map(
      res.traces.filter((t) => t.message_id).map((t) => [t.message_id as string, t])
    );
    return messages.map((m) => (byMessage.has(m.id) ? { ...m, trace: byMessage.get(m.id) } : m));
  } catch {
    // Trace data is supplementary; a trace query failure must not hide messages.
    return messages;
  }
}

export function WorkspacePage() {
  const { kbId: routeKbId } = useParams<{ kbId?: string }>();
  const navigate = useNavigate();
  const { toast } = useToast();
  const { theme, toggleTheme } = useTheme();

  // Global entity state
  const [kbs, setKbs] = useState<KnowledgeBase[]>([]);
  const [activeKbId, setActiveKbId] = useState<string>(routeKbId || "");
  const [docs, setDocs] = useState<DocumentItem[]>([]);
  const [scopedDocIdsByKB, setScopedDocIdsByKB] = useState<Record<string, string[]>>({});
  const [models, setModels] = useState<ModelView[]>([]);
  const [selectedModelId, setSelectedModelId] = useState<string>("");
  const [initialLoading, setInitialLoading] = useState(true);

  // Studio tabs & deliverables cache
  const [activeTab, setActiveTab] = useState<StudioTab>("conflict_matrix");
  const [deliverables, setDeliverables] = useState<Partial<Record<DeliverableKind, Deliverable>>>({});
  const [generatingKind, setGeneratingKind] = useState<DeliverableKind | null>(null);
  const [delivLiveScope, setDelivLiveScope] = useState<ScopeMeta | null>(null);
  const [delivProgressChars, setDelivProgressChars] = useState(0);

  // Ask tab state (per-KB conversations)
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [activeConvId, setActiveConvId] = useState<string>("");
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [askStreaming, setAskStreaming] = useState(false);
  const [askLiveScope, setAskLiveScope] = useState<ScopeMeta | null>(null);
  const [activeToolLabel, setActiveToolLabel] = useState("");

  // Popovers, Drawers & Modals
  const [kbMenuOpen, setKbMenuOpen] = useState(false);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [kbModalMode, setKbModalMode] = useState<"create" | "rename" | null>(null);
  const [kbFormName, setKbFormName] = useState("");
  const [kbFormDesc, setKbFormDesc] = useState("");
  const [kbSaving, setKbSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [emptyDragging, setEmptyDragging] = useState(false);

  // Inline citation popover & Section reader drawer
  const [citationAnchor, setCitationAnchor] = useState<ActiveCitationAnchor | null>(null);
  const [readerTarget, setReaderTarget] = useState<SectionReaderTarget | null>(null);

  // PWA install prompt
  const [installPrompt, setInstallPrompt] = useState<BeforeInstallPromptEvent | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const quickAddFileRef = useRef<HTMLInputElement>(null);
  const kbMenuRef = useRef<HTMLDivElement>(null);
  const modelMenuRef = useRef<HTMLDivElement>(null);

  const activeKB = useMemo(() => kbs.find((k) => k.id === activeKbId) ?? null, [kbs, activeKbId]);
  const scopedDocIds = useMemo(
    () => (activeKbId ? scopedDocIdsByKB[activeKbId] ?? [] : []),
    [activeKbId, scopedDocIdsByKB]
  );
  const kbConversations = useMemo(
    () => conversations.filter((c) => c.kb_id === activeKbId),
    [conversations, activeKbId]
  );

  // Listen for PWA install availability
  useEffect(() => {
    const handler = (e: Event) => {
      e.preventDefault();
      setInstallPrompt(e as BeforeInstallPromptEvent);
    };
    window.addEventListener("beforeinstallprompt", handler);
    return () => window.removeEventListener("beforeinstallprompt", handler);
  }, []);

  // Dismiss top bar dropdowns on outside click
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (kbMenuRef.current && !kbMenuRef.current.contains(target)) setKbMenuOpen(false);
      if (modelMenuRef.current && !modelMenuRef.current.contains(target)) setModelMenuOpen(false);
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, []);

  const loadModels = useCallback(async () => {
    try {
      const list = await api.listModels();
      setModels(list);
      setSelectedModelId((prev) => {
        if (prev && list.some((m) => m.id === prev)) return prev;
        const def = list.find((m) => m.is_default) ?? list[0];
        return def ? def.id : "";
      });
    } catch {
      // ignore initial auth error
    }
  }, []);

  const loadKBsAndConvs = useCallback(async () => {
    try {
      const [kbList, convList] = await Promise.all([api.listKBs(), api.listConversations()]);
      setKbs(kbList);
      setConversations(convList);
      setActiveKbId((prev) => {
        if (routeKbId && kbList.some((k) => k.id === routeKbId)) return routeKbId;
        if (prev && kbList.some((k) => k.id === prev)) return prev;
        const saved = localStorage.getItem(LAST_KB_KEY);
        if (saved && kbList.some((k) => k.id === saved)) return saved;
        return kbList[0]?.id ?? "";
      });
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载知识库列表失败", "error");
    } finally {
      setInitialLoading(false);
    }
  }, [routeKbId, toast]);

  useEffect(() => {
    void Promise.all([loadKBsAndConvs(), loadModels()]);
  }, [loadKBsAndConvs, loadModels]);

  // Sync URL param when user switches KB
  useEffect(() => {
    if (!activeKbId) return;
    localStorage.setItem(LAST_KB_KEY, activeKbId);
    if (routeKbId !== activeKbId) {
      navigate(`/kb/${activeKbId}`, { replace: true });
    }
  }, [activeKbId, routeKbId, navigate]);

  const loadDeliverablesForKB = useCallback(async (kbId: string, scopeIds: string[]) => {
    if (!kbId) {
      setDeliverables({});
      return;
    }
    try {
      const res = await api.listDeliverables(kbId, scopeIds);
      const map: Partial<Record<DeliverableKind, Deliverable>> = {};
      for (const d of res.deliverables) {
        map[d.kind] = d;
      }
      setDeliverables(map);
    } catch {
      // ignore
    }
  }, []);

  const loadDocsForKB = useCallback(
    async (kbId: string) => {
      if (!kbId) {
        setDocs([]);
        setDeliverables({});
        return;
      }
      try {
        const list = await api.listDocs(kbId);
        setDocs(list);
        const validSet = new Set(list.map((d) => d.id));
        const currentScope = (scopedDocIdsByKB[kbId] ?? []).filter((id) => validSet.has(id));
        if (currentScope.length !== (scopedDocIdsByKB[kbId] ?? []).length) {
          setScopedDocIdsByKB((prev) => ({ ...prev, [kbId]: currentScope }));
        }
        await loadDeliverablesForKB(kbId, currentScope);
      } catch (err) {
        toast(err instanceof Error ? err.message : "加载文档列表失败", "error");
      }
    },
    [scopedDocIdsByKB, loadDeliverablesForKB, toast]
  );

  // Reload docs & reset citation popover when active KB changes
  useEffect(() => {
    setCitationAnchor(null);
    setReaderTarget(null);
    if (!activeKbId) {
      setDocs([]);
      setDeliverables({});
      setActiveConvId("");
      setMessages([]);
      return;
    }
    void loadDocsForKB(activeKbId);
  }, [activeKbId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Re-evaluate deliverable staleness when scope changes
  useEffect(() => {
    if (!activeKbId) return;
    void loadDeliverablesForKB(activeKbId, scopedDocIds);
  }, [activeKbId, scopedDocIds, loadDeliverablesForKB]);

  // Select latest conversation for active KB when switching KB
  useEffect(() => {
    if (!activeKbId) return;
    const forKB = conversations.filter((c) => c.kb_id === activeKbId);
    if (forKB.length === 0) {
      setActiveConvId("");
      setMessages([]);
      return;
    }
    if (!forKB.some((c) => c.id === activeConvId)) {
      const latest = forKB[0];
      setActiveConvId(latest.id);
      void api
        .getConversation(latest.id)
        .then(async (res) => setMessages(await withConversationTraces(latest.id, res.messages)))
        .catch(() => setMessages([]));
    }
  }, [activeKbId, conversations]); // eslint-disable-line react-hooks/exhaustive-deps

  // ==================== Actions ====================

  const handleCreateOrRenameKB = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = kbFormName.trim();
    if (!name) {
      toast("请输入知识库名称", "error");
      return;
    }
    setKbSaving(true);
    try {
      if (kbModalMode === "rename" && activeKB) {
        const updated = await api.updateKB(activeKB.id, { name, description: kbFormDesc.trim() });
        setKbs((prev) => prev.map((k) => (k.id === updated.id ? updated : k)));
        toast("知识库名称已更新", "success");
      } else {
        const created = await api.createKB({ name, description: kbFormDesc.trim() });
        setKbs((prev) => [created, ...prev]);
        setActiveKbId(created.id);
        setActiveTab("conflict_matrix");
        toast(`已创建知识库「${created.name}」`, "success");
      }
      setKbModalMode(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : "保存知识库失败", "error");
    } finally {
      setKbSaving(false);
    }
  };

  const handleDeleteKB = async (kb: KnowledgeBase) => {
    if (!window.confirm(`确定删除知识库「${kb.name}」及其所有文档和成品快照吗？`)) return;
    try {
      await api.deleteKB(kb.id);
      const next = kbs.filter((k) => k.id !== kb.id);
      setKbs(next);
      if (activeKbId === kb.id) {
        setActiveKbId(next[0]?.id ?? "");
      }
      setKbMenuOpen(false);
      toast(`已删除知识库「${kb.name}」`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除失败", "error");
    }
  };

  const handleUploadFiles = async (fileList: FileList | File[]) => {
    if (!activeKbId) return;
    const files = Array.from(fileList);
    if (files.length === 0) return;

    setUploading(true);
    let okCount = 0;
    let dupCount = 0;
    let totalMS = 0;
    try {
      for (const file of files) {
        try {
          const res = await api.uploadDoc(activeKbId, file);
          if (res.meta.duplicate) dupCount++;
          else okCount++;
          totalMS += res.meta.latency_ms;
        } catch (err) {
          toast(`${file.name}：${err instanceof Error ? err.message : "上传失败"}`, "error");
        }
      }
      if (okCount > 0) {
        toast(
          `成功入库 ${okCount} 篇文档（耗时 ${totalMS}ms）${dupCount > 0 ? `，跳过 ${dupCount} 篇重复` : ""}`,
          "success"
        );
      } else if (dupCount > 0) {
        toast(`${dupCount} 篇文档已存在于当前知识库`, "info");
      }
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } finally {
      setUploading(false);
    }
  };

  const handleDeleteDoc = async (doc: DocumentItem) => {
    if (!activeKbId) return;
    try {
      await api.deleteDoc(activeKbId, doc.id);
      toast(`已删除《${doc.title}》`, "success");
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除文档失败", "error");
    }
  };

  const handleChangeScope = (nextIds: string[]) => {
    if (!activeKbId) return;
    setScopedDocIdsByKB((prev) => ({ ...prev, [activeKbId]: nextIds }));
  };

  const handleCitationClick = useCallback((citation: Citation, anchorEl: HTMLElement) => {
    const r = anchorEl.getBoundingClientRect();
    setCitationAnchor((prev) => {
      if (
        prev &&
        prev.citation.marker === citation.marker &&
        prev.citation.doc_id === citation.doc_id &&
        Math.abs(prev.rect.top - r.top) < 4
      ) {
        return null;
      }
      return {
        citation,
        rect: {
          top: r.top,
          left: r.left,
          right: r.right,
          bottom: r.bottom,
          width: r.width,
          height: r.height,
        },
      };
    });
  }, []);

  const handleOpenSectionFromCitation = useCallback(
    (c: Citation) => {
      if (!activeKbId) return;
      setReaderTarget({
        kbId: activeKbId,
        kbName: activeKB?.name,
        docId: c.doc_id,
        docTitle: c.doc_title,
        sectionNo: c.section_no,
        startLine: c.start_line,
        endLine: c.end_line,
        marker: c.marker,
      });
    },
    [activeKbId, activeKB?.name]
  );

  const handlePreviewDoc = useCallback(
    (docId: string, docTitle: string, sectionNo?: number) => {
      if (!activeKbId) return;
      setReaderTarget({
        kbId: activeKbId,
        kbName: activeKB?.name,
        docId,
        docTitle,
        sectionNo,
      });
    },
    [activeKbId, activeKB?.name]
  );

  // ==================== Generate / Refine Deliverable ====================

  const handleGenerateDeliverable = async (
    kind: DeliverableKind,
    instruction?: string,
    overrideDocIds?: string[]
  ) => {
    if (!activeKbId || generatingKind || askStreaming) return;
    if (models.length === 0) {
      toast("请先配置一个可用模型或启动本地 Ollama", "error");
      setSettingsOpen(true);
      return;
    }

    const effectiveDocIds =
      overrideDocIds && overrideDocIds.length > 0 ? overrideDocIds : scopedDocIds;

    setCitationAnchor(null);
    setGeneratingKind(kind);
    setDelivLiveScope(null);
    setDelivProgressChars(0);

    const ctrl = new AbortController();
    abortRef.current = ctrl;

    try {
      await api.generateDeliverableStream(
        activeKbId,
        kind,
        {
          doc_ids: effectiveDocIds,
          model_id: selectedModelId || undefined,
          instruction: instruction?.trim() || undefined,
        },
        {
          onScope: (meta) => setDelivLiveScope(meta),
          onProgress: (chars) => setDelivProgressChars(chars),
          onDeliverable: (d) => {
            setDeliverables((prev) => ({ ...prev, [d.kind]: d }));
            toast(
              instruction?.trim()
                ? `${d.title} 已按指令更新`
                : `${d.title} 生成完成（${d.citations.length} 处原文核验）`,
              "success"
            );
          },
          onError: (msg) => {
            toast(msg, "error");
          },
        },
        ctrl.signal
      );
    } catch (err) {
      if ((err as Error).name !== "AbortError") {
        toast(err instanceof Error ? err.message : "生成成品失败", "error");
      }
    } finally {
      setGeneratingKind(null);
      abortRef.current = null;
      // Refresh list to keep exact stale flags synchronized
      void loadDeliverablesForKB(activeKbId, scopedDocIds);
    }
  };

  // ==================== Free Ask Q&A (5th Tab) ====================

  const handleSelectConv = async (convId: string) => {
    setActiveConvId(convId);
    setCitationAnchor(null);
    try {
      const res = await api.getConversation(convId);
      setMessages(await withConversationTraces(convId, res.messages));
    } catch (err) {
      toast(err instanceof Error ? err.message : "加载对话失败", "error");
    }
  };

  const handleNewConv = async () => {
    if (!activeKbId) return;
    try {
      const conv = await api.createConversation({
        title: "新对话",
        kb_id: activeKbId,
        model_id: selectedModelId,
      });
      setConversations((prev) => [conv, ...prev]);
      setActiveConvId(conv.id);
      setMessages([]);
      setCitationAnchor(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : "新建对话失败", "error");
    }
  };

  const handleDeleteConv = async (convId: string) => {
    try {
      await api.deleteConversation(convId);
      setConversations((prev) => prev.filter((c) => c.id !== convId));
      if (activeConvId === convId) {
        setActiveConvId("");
        setMessages([]);
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "删除会话失败", "error");
    }
  };

  const handleSendAsk = async (question: string, overrideDocIds?: string[]) => {
    if (!activeKbId || askStreaming || generatingKind) return;
    if (models.length === 0) {
      toast("请先配置一个可用模型或启动本地 Ollama", "error");
      setSettingsOpen(true);
      return;
    }

    let convId = activeConvId;
    if (!convId) {
      try {
        const conv = await api.createConversation({
          title: question.slice(0, 24),
          kb_id: activeKbId,
          model_id: selectedModelId,
        });
        setConversations((prev) => [conv, ...prev]);
        convId = conv.id;
        setActiveConvId(conv.id);
      } catch (err) {
        toast(err instanceof Error ? err.message : "创建对话失败", "error");
        return;
      }
    }

    const effectiveDocIds =
      overrideDocIds && overrideDocIds.length > 0 ? overrideDocIds : scopedDocIds;

    const userMsg: ChatMessage = {
      id: `tmp-u-${Date.now()}`,
      conversation_id: convId,
      role: "user",
      content: question,
      tool_trace: [],
      citations: [],
      latency_ms: 0,
      created_at: new Date().toISOString(),
    };
    const asstId = `tmp-a-${Date.now()}`;
    const placeholder: ChatMessage = {
      id: asstId,
      conversation_id: convId,
      role: "assistant",
      content: "",
      tool_trace: [],
      citations: [],
      latency_ms: 0,
      created_at: new Date().toISOString(),
    };

    setMessages((prev) => [...prev, userMsg, placeholder]);
    setAskStreaming(true);
    setAskLiveScope(null);
    setActiveToolLabel("");
    setCitationAnchor(null);

    const ctrl = new AbortController();
    abortRef.current = ctrl;

    try {
      await api.streamChat(
        convId,
        {
          message: question,
          kb_id: activeKbId,
          doc_ids: effectiveDocIds,
          model_id: selectedModelId || undefined,
        },
        {
          onScope: (meta) => {
            setAskLiveScope(meta);
            setMessages((prev) =>
              prev.map((m) => (m.id === asstId ? { ...m, scope_meta: meta } : m))
            );
          },
          onToolStart: (tool) => {
            const labels: Record<string, string> = {
              search_kb: "正在执行 SQLite FTS5 全文检索...",
              read_section: "正在直读完整自然章节...",
              read_document: "正在读取完整文档...",
              list_documents: "正在查看知识库目录...",
            };
            setActiveToolLabel(labels[tool] || `调用 ${tool}...`);
          },
          onToolEnd: (item) => {
            setActiveToolLabel("");
            setMessages((prev) =>
              prev.map((m) =>
                m.id === asstId ? { ...m, tool_trace: [...m.tool_trace, item] } : m
              )
            );
          },
          onDelta: (delta) => {
            setMessages((prev) =>
              prev.map((m) => (m.id === asstId ? { ...m, content: m.content + delta } : m))
            );
          },
          onCitations: (citations) => {
            setMessages((prev) =>
              prev.map((m) => (m.id === asstId ? { ...m, citations } : m))
            );
          },
          onDone: (meta) => {
            setMessages((prev) =>
              prev.map((m) =>
                m.id === asstId
                  ? {
                      ...m,
                      id: meta.message_id || m.id,
                      latency_ms: meta.latency_ms,
                      fast_path: meta.fast_path,
                      scope_meta: meta.scope_meta ?? m.scope_meta,
                      trace: meta.trace ?? m.trace,
                    }
                  : m
              )
            );
          },
          onError: (msg) => {
            toast(msg, "error");
            setMessages((prev) =>
              prev.map((m) =>
                m.id === asstId && !m.content ? { ...m, content: `⚠️ ${msg}` } : m
              )
            );
          },
        },
        ctrl.signal
      );
      void api.listConversations().then(setConversations).catch(() => {});
    } catch (err) {
      if ((err as Error).name !== "AbortError") {
        toast(err instanceof Error ? err.message : "问答请求失败", "error");
      }
    } finally {
      setAskStreaming(false);
      setActiveToolLabel("");
      abortRef.current = null;
    }
  };

  const handleStopStream = () => {
    abortRef.current?.abort();
  };

  const handleBottomSubmit = (text: string, overrideDocIds: string[]) => {
    if (activeTab === "ask") {
      void handleSendAsk(text, overrideDocIds);
    } else {
      void handleGenerateDeliverable(activeTab, text, overrideDocIds);
    }
  };

  const handleExportDeliverable = (d: Deliverable) => {
    const filename = `${activeKB?.name || "PayaBase"}-${d.kind}.md`;
    downloadMarkdownFile(filename, d.markdown_text);
    toast(`已导出 ${filename}`, "success");
  };

  const handleExportConversation = () => {
    if (!activeKB || messages.length === 0) return;
    const lines: string[] = [`# ${activeKB.name} · Ask 问答记录`, ""];
    for (const m of messages) {
      lines.push(m.role === "user" ? `## Q: ${m.content}` : m.content);
      lines.push("");
      if (m.citations && m.citations.length > 0) {
        lines.push("**Sources:**");
        for (const c of m.citations) {
          lines.push(`- [${c.marker}] \`${c.doc_title}\` · §${c.section_no} · L${c.start_line}–${c.end_line}`);
        }
        lines.push("");
      }
    }
    const filename = `${activeKB.name}-ask.md`;
    downloadMarkdownFile(filename, lines.join("\n"));
    toast(`已导出 ${filename}`, "success");
  };

  const selectedModel = models.find((m) => m.id === selectedModelId) ?? models[0] ?? null;
  const inScopeCount = scopedDocIds.length > 0 ? scopedDocIds.length : docs.length;
  const isBusy = generatingKind !== null || askStreaming;

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-canvas text-ink">
      {/* Hidden Quick File Input for top-bar "+ Add" */}
      <input
        ref={quickAddFileRef}
        type="file"
        multiple
        accept=".md,.markdown,.txt,.docx,.pdf"
        className="hidden"
        onChange={(e) => {
          if (e.target.files && e.target.files.length > 0) {
            void handleUploadFiles(e.target.files);
            e.target.value = "";
          }
        }}
      />

      {/* ==================== 1. Minimalist Top Bar ==================== */}
      <header className="z-30 flex h-14 shrink-0 items-center justify-between gap-2 border-b border-line bg-surface px-3.5 md:px-6">
        {/* Left Cluster: Brand + KB Switcher + Sources Pill + Add */}
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <div className="flex shrink-0 items-center gap-2 pr-0.5">
            <BrandLogo className="h-6 w-6" />
            <span className="hidden text-[15.5px] font-bold tracking-tight text-ink sm:inline">
              PayaBase
            </span>
          </div>

          <span className="hidden h-4 w-px shrink-0 bg-line md:inline-block" />

          {/* KB Switcher (shrinks smoothly first so narrow windows never overlap) */}
          <div ref={kbMenuRef} className="relative min-w-0 max-w-[230px] shrink">
            <button
              type="button"
              onClick={() => setKbMenuOpen((v) => !v)}
              className="flex w-full min-w-0 items-center gap-1.5 rounded-xl border border-line bg-subtle/55 px-2.5 py-1.5 text-[13px] font-semibold text-ink transition hover:border-line-strong hover:bg-subtle sm:px-3"
              title={activeKB ? activeKB.name : "选择或新建知识库"}
            >
              <Folder className="h-3.5 w-3.5 shrink-0 text-ink-secondary" />
              <span className="min-w-0 truncate">
                {activeKB ? activeKB.name : "选择或新建知识库"}
              </span>
              <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
            </button>

            {kbMenuOpen && (
              <div className="animate-pop-in absolute left-0 top-full z-40 mt-1.5 w-72 rounded-2xl border border-line bg-surface p-2 shadow-popover">
                <div className="mb-1.5 flex items-center justify-between px-2 py-1 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                  <span>知识库列表（{kbs.length}）</span>
                  <button
                    type="button"
                    onClick={() => {
                      setKbMenuOpen(false);
                      setKbFormName("");
                      setKbFormDesc("");
                      setKbModalMode("create");
                    }}
                    className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] font-semibold normal-case text-accent hover:bg-accent-soft"
                  >
                    <FolderPlus className="h-3 w-3" />
                    <span>新建库</span>
                  </button>
                </div>

                <div className="scrollbar-thin max-h-64 space-y-0.5 overflow-y-auto">
                  {kbs.length === 0 ? (
                    <div className="py-6 text-center text-xs text-ink-muted">
                      还没有知识库，点击右上角「新建库」
                    </div>
                  ) : (
                    kbs.map((kb) => {
                      const active = kb.id === activeKbId;
                      return (
                        <div
                          key={kb.id}
                          onClick={() => {
                            setActiveKbId(kb.id);
                            setKbMenuOpen(false);
                          }}
                          className={`group flex cursor-pointer items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-xs transition ${
                            active
                              ? "bg-accent-soft text-accent font-semibold"
                              : "text-ink-secondary hover:bg-subtle hover:text-ink"
                          }`}
                        >
                          <div className="min-w-0 flex items-center gap-2">
                            {active ? (
                              <Check className="h-3.5 w-3.5 shrink-0 text-accent" />
                            ) : (
                              <Folder className="h-3.5 w-3.5 shrink-0 opacity-60" />
                            )}
                            <div className="min-w-0">
                              <div className="truncate">{kb.name}</div>
                              <div className="text-[10.5px] font-normal text-ink-muted">
                                {kb.doc_count} 篇文档 · {kb.total_chars.toLocaleString()} 字
                              </div>
                            </div>
                          </div>

                          <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition group-hover:opacity-100">
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                setActiveKbId(kb.id);
                                setKbFormName(kb.name);
                                setKbFormDesc(kb.description);
                                setKbModalMode("rename");
                                setKbMenuOpen(false);
                              }}
                              className="rounded-md p-1 text-ink-muted hover:bg-surface hover:text-ink"
                              title="重命名"
                            >
                              <Pencil className="h-3 w-3" />
                            </button>
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                void handleDeleteKB(kb);
                              }}
                              className="rounded-md p-1 text-ink-muted hover:bg-conflict-soft hover:text-conflict"
                              title="删除知识库"
                            >
                              <Trash2 className="h-3 w-3" />
                            </button>
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            )}
          </div>

          {/* Sources Count Pill */}
          {activeKB && (
            <>
              <button
                type="button"
                onClick={() => setSourcesOpen(true)}
                className={[
                  "inline-flex shrink-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-[12.5px] font-medium transition sm:px-3",
                  scopedDocIds.length > 0
                    ? "border-accent-border bg-accent-soft/60 text-accent hover:bg-accent-soft"
                    : "border-line bg-surface text-ink-secondary hover:border-line-strong hover:text-ink",
                ].join(" ")}
                title="点击展开 Sources 资料抽屉管理文档和勾选范围"
              >
                <FileText className="h-3.5 w-3.5 shrink-0 opacity-80" />
                <span className="whitespace-nowrap">
                  {docs.length} Sources
                  {docs.length > 0 && scopedDocIds.length > 0 && (
                    <span className="hidden md:inline"> · {inScopeCount} in scope</span>
                  )}
                  {docs.length > 0 && scopedDocIds.length === 0 && (
                    <span className="hidden lg:inline"> · All in scope</span>
                  )}
                </span>
              </button>

              {/* + Add Shortcut */}
              <button
                type="button"
                disabled={uploading}
                onClick={() => quickAddFileRef.current?.click()}
                className="inline-flex shrink-0 items-center gap-1 rounded-xl border border-line bg-surface px-2.5 py-1.5 text-[12.5px] font-semibold text-ink transition hover:border-line-strong hover:bg-subtle/60 disabled:opacity-50"
                title="快捷上传本地文档到当前知识库"
              >
                {uploading ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                ) : (
                  <Plus className="h-3.5 w-3.5" />
                )}
                <span className="hidden md:inline">Add</span>
              </button>
            </>
          )}
        </div>

        {/* Right Cluster: PWA Install + Model Capsule + Theme + Settings */}
        <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
          {installPrompt && (
            <button
              type="button"
              onClick={async () => {
                await installPrompt.prompt();
                const choice = await installPrompt.userChoice;
                if (choice.outcome === "accepted") setInstallPrompt(null);
              }}
              className="hidden items-center gap-1.5 rounded-full border border-accent-border bg-accent-soft px-3 py-1.5 text-xs font-semibold text-accent transition hover:bg-accent hover:text-accent-fg xl:inline-flex"
            >
              <Download className="h-3.5 w-3.5" />
              <span>安装桌面应用</span>
            </button>
          )}

          {/* Model Capsule Dropdown */}
          <div ref={modelMenuRef} className="relative">
            <button
              type="button"
              onClick={() => setModelMenuOpen((v) => !v)}
              className="inline-flex max-w-[140px] items-center gap-1.5 rounded-full border border-line bg-subtle/55 px-2.5 py-1.5 text-[12.5px] font-semibold text-ink transition hover:border-line-strong hover:bg-subtle sm:px-3 lg:max-w-[180px]"
              title="切换当前使用的模型"
            >
              <span
                className={`h-2 w-2 shrink-0 rounded-full ${
                  selectedModel ? "bg-accent shadow-[0_0_8px_rgba(77,107,254,0.7)]" : "bg-ink-muted"
                }`}
              />
              <span className="truncate">{selectedModel ? selectedModel.label : "配置模型"}</span>
              <ChevronDown className="h-3 w-3 shrink-0 text-ink-muted" />
            </button>

            {modelMenuOpen && (
              <div className="animate-pop-in absolute right-0 top-full z-40 mt-1.5 w-64 rounded-2xl border border-line bg-surface p-2 shadow-popover">
                <div className="mb-1 px-2 py-1 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                  切换模型
                </div>
                <div className="scrollbar-thin max-h-56 space-y-0.5 overflow-y-auto">
                  {models.length === 0 ? (
                    <div className="px-2 py-3 text-center text-xs text-ink-muted">
                      暂未配置模型，点击下方添加
                    </div>
                  ) : (
                    models.map((m) => {
                      const active = m.id === selectedModel?.id;
                      return (
                        <button
                          key={m.id}
                          type="button"
                          onClick={() => {
                            setSelectedModelId(m.id);
                            setModelMenuOpen(false);
                          }}
                          className={`flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition ${
                            active
                              ? "bg-accent-soft font-semibold text-accent"
                              : "text-ink-secondary hover:bg-subtle hover:text-ink"
                          }`}
                        >
                          <div className="min-w-0">
                            <div className="truncate">{m.label}</div>
                            <div className="truncate font-mono text-[10.5px] opacity-65">
                              {m.model_name}
                            </div>
                          </div>
                          {active && <Check className="h-3.5 w-3.5 shrink-0 text-accent" />}
                        </button>
                      );
                    })
                  )}
                </div>
                <div className="mt-1.5 border-t border-line pt-1.5">
                  <button
                    type="button"
                    onClick={() => {
                      setModelMenuOpen(false);
                      setSettingsOpen(true);
                    }}
                    className="flex w-full items-center gap-2 rounded-xl px-2.5 py-1.5 text-xs font-medium text-ink-secondary hover:bg-subtle hover:text-ink"
                  >
                    <Settings className="h-3.5 w-3.5 text-accent" />
                    <span>管理模型与连接设置...</span>
                  </button>
                </div>
              </div>
            )}
          </div>

          <button
            type="button"
            onClick={() => navigate("/eval")}
            className="rounded-xl p-2 text-ink-secondary transition hover:bg-subtle hover:text-ink"
            title="调用记录"
            aria-label="调用记录"
          >
            <Activity className="h-4 w-4" />
          </button>

          <button
            type="button"
            onClick={toggleTheme}
            className="rounded-xl p-2 text-ink-secondary transition hover:bg-subtle hover:text-ink"
            title={theme === "light" ? "切换为深空暗色" : "切换为冷灰蓝浅色"}
            aria-label="切换深浅主题"
          >
            {theme === "light" ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
          </button>

          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="rounded-xl p-2 text-ink-secondary transition hover:bg-subtle hover:text-ink"
            title="模型与访问设置"
            aria-label="模型与访问设置"
          >
            <Settings className="h-4 w-4" />
          </button>
        </div>
      </header>

      {/* ==================== 2. Centered 5-Item Studio Dock ==================== */}
      {activeKB && docs.length > 0 && (
        <div className="flex shrink-0 justify-center px-4 pt-4 pb-3">
          <nav
            className="scrollbar-thin inline-flex max-w-full items-center gap-1 overflow-x-auto rounded-full border border-line/80 bg-subtle/90 p-1 shadow-2xs"
            aria-label="Studio Deliverables"
          >
            {STUDIO_TABS.map((tab) => {
              const Icon = tab.icon;
              const active = activeTab === tab.id;
              const cached = tab.id !== "ask" ? deliverables[tab.id] : undefined;
              const isGenThis = generatingKind === tab.id;

              return (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => {
                    setActiveTab(tab.id);
                    setCitationAnchor(null);
                  }}
                  className={[
                    "inline-flex shrink-0 items-center gap-1.5 rounded-full px-3.5 py-1.5 text-[13px] font-semibold transition",
                    active
                      ? "bg-surface text-accent shadow-card"
                      : "text-ink-secondary hover:text-ink",
                  ].join(" ")}
                >
                  {isGenThis ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                  ) : (
                    <Icon className="h-3.5 w-3.5" />
                  )}
                  <span>{tab.label}</span>
                  {cached && !isGenThis && (
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        cached.is_stale ? "bg-warn" : "bg-aligned"
                      }`}
                      title={cached.is_stale ? "资料已变更，可重新生成" : "已缓存快照"}
                    />
                  )}
                </button>
              );
            })}
          </nav>
        </div>
      )}

      {/* ==================== 3. Main Centered White Workspace Card ==================== */}
      <main className="scrollbar-thin flex-1 overflow-y-auto px-4 pb-2 md:px-6">
        <div className="mx-auto w-full max-w-[1160px] py-2">
          {initialLoading ? (
            <div className="rounded-2xl border border-line bg-surface p-8 shadow-panel">
              <div className="h-6 w-48 animate-pulse rounded-lg bg-subtle" />
              <div className="mt-4 h-44 animate-pulse rounded-xl bg-subtle/60" />
            </div>
          ) : !activeKB ? (
            /* Onboarding: No KB yet */
            <div className="mx-auto mt-10 max-w-lg rounded-2xl border border-line bg-surface p-10 text-center shadow-panel">
              <div className="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-accent-soft">
                <BrandLogo className="h-7 w-7" />
              </div>
              <h1 className="text-xl font-bold tracking-tight text-ink">
                欢迎使用 PayaBase 知识工作台
              </h1>
              <p className="mt-2 text-[13.5px] leading-relaxed text-ink-secondary">
                按库隔离资料，基于单 Go 二进制与 SQLite FTS5 原文直读，一键生成可精确核验到章节行号的冲突矩阵、规则速查、一页纸综述与闪卡。
              </p>
              <button
                type="button"
                onClick={() => {
                  setKbFormName("");
                  setKbFormDesc("");
                  setKbModalMode("create");
                }}
                className="mt-6 inline-flex items-center gap-2 rounded-xl bg-accent px-5 py-2.5 text-sm font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover"
              >
                <FolderPlus className="h-4 w-4" />
                <span>新建第一个知识库</span>
              </button>
            </div>
          ) : docs.length === 0 ? (
            /* Empty KB: Upload Dropzone */
            <div
              onDragOver={(e) => {
                e.preventDefault();
                setEmptyDragging(true);
              }}
              onDragLeave={() => setEmptyDragging(false)}
              onDrop={(e) => {
                e.preventDefault();
                setEmptyDragging(false);
                if (e.dataTransfer.files?.length) void handleUploadFiles(e.dataTransfer.files);
              }}
              className={[
                "mx-auto mt-8 max-w-2xl rounded-2xl border-2 border-dashed bg-surface p-12 text-center shadow-panel transition",
                emptyDragging ? "border-accent bg-accent-soft/30" : "border-line-strong",
              ].join(" ")}
            >
              <div className="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-accent-soft text-accent">
                {uploading ? (
                  <Loader2 className="h-6 w-6 animate-spin" />
                ) : (
                  <Upload className="h-6 w-6" />
                )}
              </div>
              <h2 className="text-lg font-bold text-ink">
                向「{activeKB.name}」导入你的第一批文档
              </h2>
              <p className="mt-1.5 text-[13.5px] text-ink-secondary">
                支持 Markdown (.md)、纯文本 (.txt)、Word (.docx) 与 PDF (.pdf)，纯 Go 毫秒级切分自然章节并建 FTS5 索引。
              </p>
              <button
                type="button"
                disabled={uploading}
                onClick={() => quickAddFileRef.current?.click()}
                className="mt-6 inline-flex items-center gap-2 rounded-xl bg-accent px-5 py-2.5 text-sm font-semibold text-accent-fg shadow-card transition hover:bg-accent-hover disabled:opacity-50"
              >
                <Plus className="h-4 w-4" />
                <span>{uploading ? "解析入库中..." : "选择文件上传（支持多选）"}</span>
              </button>
            </div>
          ) : (
            /* Main Deliverable or Ask White Card */
            <div className="rounded-2xl border border-line bg-surface shadow-panel">
              {activeTab === "ask" ? (
                <AskView
                  kbName={activeKB.name}
                  docs={docs}
                  conversations={kbConversations}
                  activeConvId={activeConvId}
                  messages={messages}
                  streaming={askStreaming}
                  liveScope={askLiveScope}
                  activeToolLabel={activeToolLabel}
                  activeCitationMarker={citationAnchor?.citation.marker}
                  onSelectConv={(id) => void handleSelectConv(id)}
                  onNewConv={() => void handleNewConv()}
                  onDeleteConv={(id) => void handleDeleteConv(id)}
                  onQuickPrompt={(p) => void handleSendAsk(p)}
                  onCitationClick={handleCitationClick}
                  onOpenSources={() => setSourcesOpen(true)}
                  onPreviewDoc={(docId, title) => handlePreviewDoc(docId, title)}
                  onExportConversation={handleExportConversation}
                />
              ) : (
                <DeliverablePanel
                  kind={activeTab}
                  kbName={activeKB.name}
                  docs={docs}
                  scopedDocIds={scopedDocIds}
                  deliverable={deliverables[activeTab]}
                  generating={generatingKind === activeTab}
                  liveScope={delivLiveScope}
                  progressChars={delivProgressChars}
                  activeCitationMarker={citationAnchor?.citation.marker}
                  onGenerate={(instr) => void handleGenerateDeliverable(activeTab, instr)}
                  onExportMD={handleExportDeliverable}
                  onCitationClick={handleCitationClick}
                  onOpenSources={() => setSourcesOpen(true)}
                  onPreviewDoc={(docId, title) => handlePreviewDoc(docId, title)}
                />
              )}
            </div>
          )}
        </div>
      </main>

      {/* ==================== 4. Bottom Floating @Scope Command Capsule ==================== */}
      {activeKB && docs.length > 0 && (
        <div className="shrink-0 bg-gradient-to-t from-canvas via-canvas/95 to-transparent">
          <BottomScopeBar
            activeTab={activeTab}
            docs={docs}
            scopedDocIds={scopedDocIds}
            busy={isBusy}
            disabled={!activeKB || docs.length === 0}
            onSubmit={handleBottomSubmit}
            onStop={isBusy ? handleStopStream : undefined}
          />
        </div>
      )}

      {/* ==================== 5. Global Popovers, Drawers & Modals ==================== */}
      <CitationPopover
        anchor={citationAnchor}
        onClose={() => setCitationAnchor(null)}
        onOpenSection={handleOpenSectionFromCitation}
      />

      <SectionReaderDrawer
        target={readerTarget}
        onClose={() => setReaderTarget(null)}
      />

      {activeKB && (
        <SourcesDrawer
          open={sourcesOpen}
          kbId={activeKB.id}
          kbName={activeKB.name}
          docs={docs}
          scopedDocIds={scopedDocIds}
          uploading={uploading}
          onClose={() => setSourcesOpen(false)}
          onChangeScope={handleChangeScope}
          onUploadFiles={handleUploadFiles}
          onDeleteDoc={handleDeleteDoc}
          onPreviewSection={(docId, title, secNo) => {
            setSourcesOpen(false);
            handlePreviewDoc(docId, title, secNo);
          }}
        />
      )}

      <SettingsModal
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        onModelsUpdated={loadModels}
      />

      {/* Create / Rename KB Modal */}
      {kbModalMode && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/35 p-4 backdrop-blur-[2px]"
          onClick={() => setKbModalMode(null)}
        >
          <div
            className="animate-pop-in w-full max-w-md rounded-2xl border border-line bg-surface p-6 shadow-float"
            onClick={(e) => e.stopPropagation()}
          >
            <h2 className="text-[16px] font-bold text-ink">
              {kbModalMode === "rename" ? "重命名知识库" : "新建知识库"}
            </h2>
            <p className="mt-0.5 text-xs text-ink-muted">
              按业务主题或项目隔离文档，避免跨库串味
            </p>
            <form onSubmit={(e) => void handleCreateOrRenameKB(e)} className="mt-4 space-y-3.5">
              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  知识库名称 *
                </label>
                <input
                  type="text"
                  autoFocus
                  value={kbFormName}
                  onChange={(e) => setKbFormName(e.target.value)}
                  placeholder="例如：Q4_Gateway_RFP / 公司报销制度"
                  className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 text-sm text-ink outline-none focus:border-accent focus:bg-surface"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  简介（可选）
                </label>
                <textarea
                  rows={2}
                  value={kbFormDesc}
                  onChange={(e) => setKbFormDesc(e.target.value)}
                  placeholder="记录这个库包含哪些文档或用途..."
                  className="w-full resize-none rounded-xl border border-line bg-subtle/40 px-3 py-2 text-xs text-ink outline-none focus:border-accent focus:bg-surface"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setKbModalMode(null)}
                  className="rounded-xl border border-line px-4 py-2 text-xs font-medium text-ink-secondary hover:bg-subtle"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={kbSaving}
                  className="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card hover:bg-accent-hover disabled:opacity-50"
                >
                  {kbSaving ? "保存中..." : kbModalMode === "rename" ? "保存" : "创建"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
