import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import {
  Activity,
  ArrowRight,
  Check,
  ChevronDown,
  Download,
  Folder,
  FolderPlus,
  Loader2,
  Moon,
  Pencil,
  Plug2,
  Plus,
  Search,
  Settings,
  Sun,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import { api } from "@/lib/api";
import { connectorStatusDotClass } from "@/lib/feishu";
import { useI18n } from "@/lib/i18n";
import { useTheme } from "@/lib/theme";
import type {
  ChatMessage,
  Citation,
  Conversation,
  Deliverable,
  DeliverableKind,
  DocumentItem,
  FeishuStatus,
  KnowledgeBase,
  ModelView,
  ScopeMeta,
  StudioTab,
} from "@/types";
import { AskToolbarActions, AskView } from "@/components/AskView";
import { BottomScopeBar } from "@/components/BottomScopeBar";
import { BrandLogo } from "@/components/BrandLogo";
import {
  CitationCard,
  CitationPopover,
  type ActiveCitationAnchor,
} from "@/components/CitationPopover";
import { ConnectorsModal } from "@/components/ConnectorsModal";
import { DeliverablePanel } from "@/components/DeliverableViews";
import { FeishuImportModal } from "@/components/FeishuImportModal";
import { FeishuLogo } from "@/components/FeishuLogo";
import { SectionReaderDrawer, type SectionReaderTarget } from "@/components/SectionReaderDrawer";
import { SettingsModal } from "@/components/SettingsModal";
import { SourcesDrawer } from "@/components/SourcesDrawer";
import { useToast } from "@/components/Toast";

const LAST_KB_KEY = "payabase_last_kb_id";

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
  const { locale, t, toggleLocale } = useI18n();

  const studioTabs: { id: StudioTab; label: string }[] = useMemo(
    () => [
      { id: "ask", label: t.tabAsk },
      { id: "one_page_brief", label: t.tabOnePageBrief },
      { id: "key_rules", label: t.tabKeyRules },
      { id: "conflict_matrix", label: t.tabConflictMatrix },
      { id: "flashcards", label: t.tabFlashcards },
    ],
    [t]
  );

  // Viewport scroll shadow state + ultra-wide (>= 1500px) fixed right-margin citation card
  const [viewportScrolled, setViewportScrolled] = useState(false);
  const [isUltraWide, setIsUltraWide] = useState<boolean>(() =>
    typeof window !== "undefined" ? window.innerWidth >= 1500 : false
  );

  useEffect(() => {
    const mq = window.matchMedia("(min-width: 1500px)");
    const onChange = (e: MediaQueryListEvent) => setIsUltraWide(e.matches);
    setIsUltraWide(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  // Global entity state
  const [kbs, setKbs] = useState<KnowledgeBase[]>([]);
  const [activeKbId, setActiveKbId] = useState<string>(routeKbId || "");
  const [docs, setDocs] = useState<DocumentItem[]>([]);
  const [scopedDocIdsByKB, setScopedDocIdsByKB] = useState<Record<string, string[]>>({});
  const [models, setModels] = useState<ModelView[]>([]);
  const [selectedModelId, setSelectedModelId] = useState<string>("");
  const [initialLoading, setInitialLoading] = useState(true);

  // Studio tabs & deliverables cache (Ask is default landing view)
  const [activeTab, setActiveTab] = useState<StudioTab>("ask");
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
  const [kbSearchQuery, setKbSearchQuery] = useState("");
  const [importMenuOpen, setImportMenuOpen] = useState(false);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [connectorsOpen, setConnectorsOpen] = useState(false);
  const [feishuImportOpen, setFeishuImportOpen] = useState(false);
  const [feishuStatus, setFeishuStatus] = useState<FeishuStatus | null>(null);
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
  const importMenuRef = useRef<HTMLDivElement>(null);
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
  const filteredKBs = useMemo(() => {
    const q = kbSearchQuery.trim().toLowerCase();
    if (!q) return kbs;
    return kbs.filter(
      (kb) =>
        kb.name.toLowerCase().includes(q) || (kb.description || "").toLowerCase().includes(q)
    );
  }, [kbs, kbSearchQuery]);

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
      if (kbMenuRef.current && !kbMenuRef.current.contains(target)) {
        setKbMenuOpen(false);
        setKbSearchQuery("");
      }
      if (importMenuRef.current && !importMenuRef.current.contains(target)) {
        setImportMenuOpen(false);
      }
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
      toast(err instanceof Error ? err.message : t.errLoadKBs, "error");
    } finally {
      setInitialLoading(false);
    }
  }, [routeKbId, toast, t.errLoadKBs]);

  const loadFeishuStatus = useCallback(async () => {
    try {
      const st = await api.getFeishuStatus();
      setFeishuStatus(st);
      return st;
    } catch {
      return null;
    }
  }, []);

  useEffect(() => {
    void Promise.all([loadKBsAndConvs(), loadModels(), loadFeishuStatus()]);
  }, [loadKBsAndConvs, loadModels, loadFeishuStatus]);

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

  const prevDocStatusRef = useRef<Map<string, string>>(new Map());
  const prevDocStatusKbRef = useRef<string>("");

  const applyDocListUpdate = useCallback(
    (kbId: string, list: DocumentItem[], notifyTransitions: boolean) => {
      if (prevDocStatusKbRef.current !== kbId) {
        prevDocStatusRef.current = new Map(list.map((d) => [d.id, d.parse_status || "ready"]));
        prevDocStatusKbRef.current = kbId;
      } else if (notifyTransitions) {
        const prevMap = prevDocStatusRef.current;
        let finishedCount = 0;
        for (const d of list) {
          const prevStatus = prevMap.get(d.id);
          const nextStatus = d.parse_status || "ready";
          if (
            (prevStatus === "pending" || prevStatus === "parsing") &&
            nextStatus === "ready"
          ) {
            finishedCount++;
            toast(
              locale === "zh" ? `解析完成 · ${d.title}` : `Parsed · ${d.title}`,
              "success",
              { key: `parse:${d.id}` }
            );
          } else if (
            (prevStatus === "pending" || prevStatus === "parsing") &&
            nextStatus === "failed"
          ) {
            finishedCount++;
            toast(
              locale === "zh"
                ? `解析失败 · ${d.title}`
                : `Parse failed · ${d.title}`,
              "error",
              { key: `parse:${d.id}` }
            );
          }
        }
        prevDocStatusRef.current = new Map(list.map((d) => [d.id, d.parse_status || "ready"]));
        if (finishedCount > 0) {
          void loadKBsAndConvs();
        }
      } else {
        prevDocStatusRef.current = new Map(list.map((d) => [d.id, d.parse_status || "ready"]));
      }

      setDocs(list);
      const validSet = new Set(list.map((d) => d.id));
      const currentScope = (scopedDocIdsByKB[kbId] ?? []).filter((id) => validSet.has(id));
      if (currentScope.length !== (scopedDocIdsByKB[kbId] ?? []).length) {
        setScopedDocIdsByKB((prev) => ({ ...prev, [kbId]: currentScope }));
      }
      return currentScope;
    },
    [scopedDocIdsByKB, locale, toast, loadKBsAndConvs]
  );

  const loadDocsForKB = useCallback(
    async (kbId: string, silent = false) => {
      if (!kbId) {
        setDocs([]);
        setDeliverables({});
        return;
      }
      try {
        const list = await api.listDocs(kbId);
        const currentScope = applyDocListUpdate(kbId, list, silent);
        if (!silent) {
          await loadDeliverablesForKB(kbId, currentScope);
        }
      } catch (err) {
        if (!silent) {
          toast(err instanceof Error ? err.message : t.errLoadDocs, "error");
        }
      }
    },
    [applyDocListUpdate, loadDeliverablesForKB, toast, t.errLoadDocs]
  );

  // Smart on-demand 1.5s polling: active ONLY while the current KB has pending/parsing documents.
  const hasInFlightDocs = useMemo(
    () => docs.some((d) => d.parse_status === "pending" || d.parse_status === "parsing"),
    [docs]
  );

  useEffect(() => {
    if (!activeKbId || !hasInFlightDocs) return;
    const timer = window.setInterval(() => {
      void loadDocsForKB(activeKbId, true);
    }, 1500);
    return () => window.clearInterval(timer);
  }, [activeKbId, hasInFlightDocs, loadDocsForKB]);

  // Reload docs & reset citation popover when active KB changes
  // Reset active chat to Welcome Hub whenever active KB changes
  useEffect(() => {
    setCitationAnchor(null);
    setReaderTarget(null);
    setActiveConvId("");
    setMessages([]);
    setViewportScrolled(false);
    if (!activeKbId) {
      setDocs([]);
      setDeliverables({});
      return;
    }
    void loadDocsForKB(activeKbId);
  }, [activeKbId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Re-evaluate deliverable staleness when scope changes
  useEffect(() => {
    if (!activeKbId) return;
    void loadDeliverablesForKB(activeKbId, scopedDocIds);
  }, [activeKbId, scopedDocIds, loadDeliverablesForKB]);

  // ==================== Actions ====================

  const handleCreateOrRenameKB = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = kbFormName.trim();
    if (!name) {
      toast(t.errKBNameRequired, "error");
      return;
    }
    setKbSaving(true);
    try {
      if (kbModalMode === "rename" && activeKB) {
        const updated = await api.updateKB(activeKB.id, { name, description: kbFormDesc.trim() });
        setKbs((prev) => prev.map((k) => (k.id === updated.id ? updated : k)));
        toast(t.toastKBRenamed, "success");
      } else {
        const created = await api.createKB({ name, description: kbFormDesc.trim() });
        setKbs((prev) => [created, ...prev]);
        setActiveKbId(created.id);
        setActiveTab("ask");
        toast(t.toastKBCreated(created.name), "success");
      }
      setKbModalMode(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errKBSaveFailed, "error");
    } finally {
      setKbSaving(false);
    }
  };

  const handleDeleteKB = async (kb: KnowledgeBase) => {
    if (!window.confirm(t.confirmDeleteKB(kb.name))) return;
    try {
      await api.deleteKB(kb.id);
      const next = kbs.filter((k) => k.id !== kb.id);
      setKbs(next);
      if (activeKbId === kb.id) {
        setActiveKbId(next[0]?.id ?? "");
      }
      setKbMenuOpen(false);
      setKbSearchQuery("");
      toast(t.toastKBDeleted(kb.name), "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errDeleteFailed, "error");
    }
  };

  const handleUploadFiles = async (fileList: FileList | File[]) => {
    if (!activeKbId) return;
    const files = Array.from(fileList);
    if (files.length === 0) return;

    setUploading(true);
    let okCount = 0;
    const queuedDocIds: string[] = [];
    let dupCount = 0;
    let totalMS = 0;
    const autoUpgradeNotes: string[] = [];
    try {
      for (const file of files) {
        try {
          const res = await api.uploadDoc(activeKbId, file);
          if (res.meta.duplicate) {
            dupCount++;
          } else if (res.meta.queued) {
            queuedDocIds.push(res.data.id);
          } else {
            okCount++;
            if (res.meta.engine_used && res.meta.engine_used !== "builtin" && res.meta.auto_note) {
              autoUpgradeNotes.push(`${file.name}：${res.meta.auto_note}`);
            }
          }
          totalMS += res.meta.latency_ms;
        } catch (err) {
          toast(`${file.name}：${err instanceof Error ? err.message : t.errUploadFailed}`, "error");
        }
      }
      if (okCount > 0) {
        toast(t.toastUploadSummary(okCount, totalMS, dupCount), "success");
        if (autoUpgradeNotes.length > 0) {
          toast(autoUpgradeNotes[0], "info");
        }
      }
      if (queuedDocIds.length === 1) {
        toast(locale === "zh" ? "正在后台解析…" : "Parsing in background…", "info", {
          key: `parse:${queuedDocIds[0]}`,
        });
      } else if (queuedDocIds.length > 1) {
        toast(
          locale === "zh"
            ? `正在后台解析 ${queuedDocIds.length} 份 PDF…`
            : `Parsing ${queuedDocIds.length} PDFs…`,
          "info",
          { key: "parse:batch" }
        );
      } else if (okCount === 0 && dupCount > 0) {
        toast(t.toastUploadDuplicates(dupCount), "info");
      }
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } finally {
      setUploading(false);
    }
  };

  const handleRetryDoc = async (doc: DocumentItem) => {
    if (!activeKbId) return;
    const parseKey = `parse:${doc.id}`;
    try {
      const res = await api.reparseDoc(activeKbId, doc.id);
      if (res.meta.queued) {
        toast(locale === "zh" ? "正在后台解析…" : "Parsing in background…", "info", {
          key: parseKey,
        });
      } else {
        toast(locale === "zh" ? `解析完成 · ${doc.title}` : `Parsed · ${doc.title}`, "success", {
          key: parseKey,
        });
      }
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errUploadFailed, "error", { key: parseKey });
    }
  };

  const handleDeleteDoc = async (doc: DocumentItem) => {
    if (!activeKbId) return;
    try {
      await api.deleteDoc(activeKbId, doc.id);
      toast(t.toastDocDeleted(doc.title), "success");
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errDocDeleteFailed, "error");
    }
  };

  const handleOpenFeishuImport = async () => {
    setImportMenuOpen(false);
    if (!activeKbId) return;
    const latest = feishuStatus ?? (await loadFeishuStatus());
    if (latest?.state !== "connected") {
      toast(locale === "zh" ? "请先完成飞书授权登录" : "Please sign in to Feishu first", "info");
      setSourcesOpen(false);
      setConnectorsOpen(true);
      return;
    }
    setSourcesOpen(false);
    setConnectorsOpen(false);
    setFeishuImportOpen(true);
  };

  const handleSyncFeishuDoc = async (doc: DocumentItem) => {
    if (!activeKbId) return;
    try {
      const res = await api.syncFeishuDoc(activeKbId, doc.id);
      if (res.unchanged) {
        toast(
          locale === "zh"
            ? `已是最新${res.revision_id ? `（rev.${res.revision_id}）` : ""}`
            : "Already up to date",
          "info"
        );
      } else {
        toast(
          locale === "zh"
            ? `已同步至${res.revision_id ? ` rev.${res.revision_id}` : "最新版本"}`
            : `Synced${res.revision_id ? ` rev.${res.revision_id}` : ""}`,
          "success"
        );
      }
      await Promise.all([loadDocsForKB(activeKbId), loadKBsAndConvs()]);
    } catch (err) {
      toast(
        err instanceof Error
          ? err.message
          : locale === "zh"
            ? "同步飞书文档失败"
            : "Failed to sync Feishu document",
        "error"
      );
    }
  };

  const handleChangeScope = (nextIds: string[]) => {
    if (!activeKbId) return;
    setScopedDocIdsByKB((prev) => ({ ...prev, [activeKbId]: nextIds }));
  };

  const handleCitationClick = useCallback(
    (citation: Citation, anchorEl: HTMLElement, instanceId: string) => {
      const r = anchorEl.getBoundingClientRect();
      setCitationAnchor((prev) => {
        if (prev && prev.instanceId === instanceId) {
          return null;
        }
        return {
          citation,
          instanceId,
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
    },
    []
  );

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
      toast(t.errNoModelConfigured, "error");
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
                ? t.toastDelivRefined(d.title)
                : t.toastDelivGenerated(d.title, d.citations.length),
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
        toast(err instanceof Error ? err.message : t.errDelivGenFailed, "error");
      }
    } finally {
      setGeneratingKind(null);
      abortRef.current = null;
      // Refresh list to keep exact stale flags synchronized
      void loadDeliverablesForKB(activeKbId, scopedDocIds);
    }
  };

  // ==================== Free Ask Q&A (Primary Tab) ====================

  const handleSelectConv = async (convId: string) => {
    setActiveConvId(convId);
    setCitationAnchor(null);
    setViewportScrolled(false);
    try {
      const res = await api.getConversation(convId);
      setMessages(await withConversationTraces(convId, res.messages));
    } catch (err) {
      toast(err instanceof Error ? err.message : t.errConvLoadFailed, "error");
    }
  };

  const handleNewConv = () => {
    setActiveConvId("");
    setMessages([]);
    setCitationAnchor(null);
    setViewportScrolled(false);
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
      toast(err instanceof Error ? err.message : t.errConvDeleteFailed, "error");
    }
  };

  const handleSendAsk = async (question: string, overrideDocIds?: string[]) => {
    if (!activeKbId || askStreaming || generatingKind) return;
    if (models.length === 0) {
      toast(t.errNoModelConfigured, "error");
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
        toast(err instanceof Error ? err.message : t.errConvCreateFailed, "error");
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
              search_kb: t.toolLabelSearch,
              read_section: t.toolLabelReadSection,
              read_document: t.toolLabelReadDoc,
              list_documents: t.toolLabelListDocs,
            };
            setActiveToolLabel(labels[tool] || t.toolLabelGeneric(tool));
          },
          onToolEnd: (item) => {
            setActiveToolLabel("");
            setMessages((prev) =>
              prev.map((m) =>
                m.id === asstId ? { ...m, tool_trace: [...m.tool_trace, item] } : m
              )
            );
          },
          onAnswerReset: () => {
            setMessages((prev) =>
              prev.map((m) => (m.id === asstId ? { ...m, content: "" } : m))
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
        toast(err instanceof Error ? err.message : t.errAskFailed, "error");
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
    toast(t.toastExported(filename), "success");
  };

  const handleExportConversation = () => {
    if (!activeKB || messages.length === 0) return;
    const lines: string[] = [t.exportAskHeader(activeKB.name), ""];
    for (const m of messages) {
      lines.push(m.role === "user" ? `## Q: ${m.content}` : m.content);
      lines.push("");
      if (m.citations && m.citations.length > 0) {
        lines.push(`**${t.verifiedSources}:**`);
        for (const c of m.citations) {
          lines.push(`- [${c.marker}] \`${c.doc_title}\` · §${c.section_no} · L${c.start_line}–${c.end_line}`);
        }
        lines.push("");
      }
    }
    const filename = `${activeKB.name}-ask.md`;
    downloadMarkdownFile(filename, lines.join("\n"));
    toast(t.toastExported(filename), "success");
  };

  const selectedModel = models.find((m) => m.id === selectedModelId) ?? models[0] ?? null;
  const inScopeCount = scopedDocIds.length > 0 ? scopedDocIds.length : docs.length;
  const isBusy = generatingKind !== null || askStreaming;
  const useRightMarginCitation =
    isUltraWide && activeTab === "ask" && messages.length > 0;

  return (
    <div className="ceramic-canvas flex h-screen flex-col overflow-hidden text-ink">
      {/* Hidden Quick File Input for top-bar "+ 导入" */}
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

      {/* ==================== 1. Fixed 48px Ceramic Glass Ghost Top Bar ==================== */}
      <header className="topbar-glass z-30 flex h-12 shrink-0 items-center justify-between gap-2 px-4 md:px-6">
        {/* Left Cluster: Brand / KB Switcher · N 篇资料 · + 导入 */}
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <div className="flex shrink-0 items-center gap-2 pr-0.5">
            <BrandLogo className="h-6 w-6" />
            <span className="hidden text-[15px] font-semibold tracking-[-0.02em] text-ink md:inline">
              PayaBase
            </span>
          </div>

          <span className="hidden select-none text-[14px] text-[#CBD5E1] dark:text-white/20 md:inline">
            /
          </span>

          {/* Borderless Ghost KB Switcher */}
          <div ref={kbMenuRef} className="relative min-w-0 max-w-[240px] shrink lg:max-w-[300px]">
            <button
              type="button"
              onClick={() =>
                setKbMenuOpen((v) => {
                  if (v) setKbSearchQuery("");
                  return !v;
                })
              }
              className="flex w-full min-w-0 items-center gap-1 rounded-lg px-2 py-1.5 text-[13px] font-medium text-ink transition hover:bg-ink/[0.045] dark:hover:bg-white/[0.06]"
              title={activeKB ? activeKB.name : t.selectOrCreateKB}
            >
              <span className="min-w-0 truncate">
                {activeKB ? activeKB.name : t.selectOrCreateKB}
              </span>
              <ChevronDown className="h-3.5 w-3.5 shrink-0 text-ink-muted" />
            </button>

            {kbMenuOpen && (
              <div className="animate-pop-in ceramic-card absolute left-0 top-full z-40 mt-1.5 w-72 rounded-2xl p-2">
                <div className="mb-1.5 flex items-center justify-between px-2 py-1 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                  <span>{t.kbListCount(kbs.length)}</span>
                  <button
                    type="button"
                    onClick={() => {
                      setKbMenuOpen(false);
                      setKbSearchQuery("");
                      setKbFormName("");
                      setKbFormDesc("");
                      setKbModalMode("create");
                    }}
                    className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] font-semibold normal-case text-accent hover:bg-accent-soft"
                  >
                    <FolderPlus className="h-3 w-3" />
                    <span>{t.newKBShort}</span>
                  </button>
                </div>

                {kbs.length > 0 && (
                  <div className="relative mb-1.5 px-1">
                    <Search className="pointer-events-none absolute left-3.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-muted" />
                    <input
                      type="text"
                      value={kbSearchQuery}
                      onChange={(e) => setKbSearchQuery(e.target.value)}
                      placeholder={t.kbSearchPlaceholder}
                      className="w-full rounded-xl border border-line bg-subtle/45 py-1.5 pl-8 pr-7 text-xs text-ink outline-none transition placeholder:text-ink-muted focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                    />
                    {kbSearchQuery && (
                      <button
                        type="button"
                        onClick={() => setKbSearchQuery("")}
                        className="absolute right-2.5 top-1/2 -translate-y-1/2 rounded p-0.5 text-ink-muted hover:text-ink"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                )}

                <div className="scrollbar-thin max-h-64 space-y-0.5 overflow-y-auto">
                  {kbs.length === 0 ? (
                    <div className="py-6 text-center text-xs text-ink-muted">{t.kbEmptyHint}</div>
                  ) : filteredKBs.length === 0 ? (
                    <div className="py-5 text-center text-xs text-ink-muted">{t.kbNoMatch}</div>
                  ) : (
                    filteredKBs.map((kb) => {
                      const active = kb.id === activeKbId;
                      return (
                        <div
                          key={kb.id}
                          onClick={() => {
                            setActiveKbId(kb.id);
                            setKbMenuOpen(false);
                            setKbSearchQuery("");
                          }}
                          className={`group flex cursor-pointer items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-xs transition ${
                            active
                              ? "bg-accent-soft font-semibold text-accent"
                              : "text-ink-secondary hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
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
                                {t.docCountShort(kb.doc_count, kb.total_chars.toLocaleString())}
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
                                setKbSearchQuery("");
                              }}
                              className="rounded-md p-1 text-ink-muted hover:bg-surface hover:text-ink"
                              title={t.rename}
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
                              title={t.deleteKB}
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

          {/* Borderless Ghost Sources Trigger & Quick Upload */}
          {activeKB && (
            <>
              <button
                type="button"
                onClick={() => setSourcesOpen(true)}
                className={[
                  "inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-lg px-2.5 py-1.5 text-[13px] transition",
                  scopedDocIds.length > 0
                    ? "bg-accent-soft font-medium text-accent"
                    : "text-[#475569] hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink",
                ].join(" ")}
                title={t.sourcesTooltip}
              >
                <span>
                  {t.sourcesCount(docs.length)}
                  {docs.length > 0 && scopedDocIds.length > 0 && (
                    <span className="hidden lg:inline"> {t.sourcesInScope(inScopeCount)}</span>
                  )}
                </span>
              </button>

              <div ref={importMenuRef} className="relative">
                <button
                  type="button"
                  disabled={uploading}
                  onClick={() => {
                    setKbMenuOpen(false);
                    setImportMenuOpen((v) => !v);
                  }}
                  className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-lg px-2 py-1.5 text-[13px] text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink disabled:opacity-50 dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
                  title={t.addDocTooltip}
                >
                  {uploading ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />
                  ) : (
                    <Plus className="h-3.5 w-3.5" />
                  )}
                  <span className="hidden sm:inline">{t.addDoc}</span>
                </button>

                {importMenuOpen && (
                  <div className="animate-pop-in ceramic-card absolute left-0 top-full z-40 mt-1.5 w-44 rounded-2xl p-1.5">
                    <button
                      type="button"
                      onClick={() => {
                        setImportMenuOpen(false);
                        quickAddFileRef.current?.click();
                      }}
                      className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-xs text-ink-secondary transition hover:bg-subtle hover:text-ink"
                    >
                      <Upload className="h-3.5 w-3.5 text-accent" />
                      <span>{locale === "zh" ? "本地文件" : "Local Files"}</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleOpenFeishuImport()}
                      className="mt-0.5 flex w-full items-center justify-between rounded-xl px-2.5 py-2 text-xs font-medium text-ink transition hover:bg-subtle"
                    >
                      <span className="inline-flex items-center gap-2">
                        <FeishuLogo className="h-3.5 w-3.5 shrink-0" />
                        <span>{locale === "zh" ? "飞书知识库" : "Feishu Wiki"}</span>
                      </span>
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${connectorStatusDotClass(
                          feishuStatus?.state
                        )}`}
                      />
                    </button>
                  </div>
                )}
              </div>
            </>
          )}
        </div>

        {/* Right Cluster: PWA Install + Ghost Mono Model + EN + Theme + Settings */}
        <div className="flex shrink-0 items-center gap-1">
          {installPrompt && (
            <button
              type="button"
              onClick={async () => {
                await installPrompt.prompt();
                const choice = await installPrompt.userChoice;
                if (choice.outcome === "accepted") setInstallPrompt(null);
              }}
              className="hidden items-center gap-1 rounded-lg px-2.5 py-1.5 text-[12.5px] font-medium text-accent transition hover:bg-accent-soft xl:inline-flex"
            >
              <Download className="h-3.5 w-3.5" />
              <span>{t.installPWA}</span>
            </button>
          )}

          {/* Borderless Ghost Model Selector */}
          <div ref={modelMenuRef} className="relative">
            <button
              type="button"
              onClick={() => setModelMenuOpen((v) => !v)}
              className="inline-flex max-w-[135px] items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink sm:max-w-[165px] dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
              title={t.switchModelTooltip}
            >
              <span
                className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                  selectedModel ? "bg-aligned" : "bg-ink-muted"
                }`}
              />
              <span className="truncate font-mono text-[12.5px]">
                {selectedModel ? selectedModel.label : t.configureModel}
              </span>
              <ChevronDown className="h-3 w-3 shrink-0 text-ink-muted" />
            </button>

            {modelMenuOpen && (
              <div className="animate-pop-in ceramic-card absolute right-0 top-full z-40 mt-1.5 w-64 rounded-2xl p-2">
                <div className="mb-1 px-2 py-1 text-[11px] font-semibold uppercase tracking-wider text-ink-muted">
                  {t.switchModel}
                </div>
                <div className="scrollbar-thin max-h-56 space-y-0.5 overflow-y-auto">
                  {models.length === 0 ? (
                    <div className="px-2 py-3 text-center text-xs text-ink-muted">
                      {t.noModelHint}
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
                              : "text-ink-secondary hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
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
                    className="flex w-full items-center gap-2 rounded-xl px-2.5 py-1.5 text-xs font-medium text-ink-secondary hover:bg-subtle hover:text-ink dark:hover:bg-white/[0.06]"
                  >
                    <Settings className="h-3.5 w-3.5 text-accent" />
                    <span>{t.manageModels}</span>
                  </button>
                </div>
              </div>
            )}
          </div>

          <button
            type="button"
            onClick={() => navigate("/eval")}
            className="rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title="调用记录"
            aria-label="调用记录"
          >
            <Activity className="h-4 w-4" />
          </button>

          <button
            type="button"
            onClick={() => setConnectorsOpen(true)}
            className="relative rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={locale === "zh" ? "连接器" : "Connectors"}
            aria-label={locale === "zh" ? "连接器" : "Connectors"}
          >
            <Plug2 className="h-4 w-4" />
            <span
              className={`absolute right-1 top-1 h-1.5 w-1.5 rounded-full ${connectorStatusDotClass(
                feishuStatus?.state
              )} ring-2 ring-white dark:ring-[#141416]`}
            />
          </button>

          <button
            type="button"
            onClick={toggleLocale}
            className="inline-flex h-7 min-w-[28px] items-center justify-center rounded-lg px-1.5 text-[12px] font-medium text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={t.switchLangTooltip}
            aria-label={t.switchLangTooltip}
          >
            {t.langToggleLabel}
          </button>

          <button
            type="button"
            onClick={toggleTheme}
            className="rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={theme === "light" ? t.switchToDark : t.switchToLight}
            aria-label={t.switchThemeAria}
          >
            {theme === "light" ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
          </button>

          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="rounded-lg p-1.5 text-[#475569] transition hover:bg-ink/[0.045] hover:text-ink dark:text-ink-secondary dark:hover:bg-white/[0.06] dark:hover:text-ink"
            title={t.settingsTooltip}
            aria-label={t.settingsTooltip}
          >
            <Settings className="h-4 w-4" />
          </button>
        </div>
      </header>

      {/* ==================== 2. Compact Sticky Centered macOS Recessed 5-Mode Sub-Nav ==================== */}
      {activeKB && docs.length > 0 && (
        <div
          className={[
            "z-20 flex shrink-0 items-center justify-between gap-3 border-b border-transparent px-4 py-2 transition md:px-6",
            viewportScrolled ? "subnav-scrolled" : "",
          ].join(" ")}
        >
          {/* Left Optical Spacer */}
          <div className="hidden w-[180px] shrink-0 lg:block" />

          {/* Centered Recessed macOS Sequoia 5-Mode Capsule Track */}
          <nav
            className="recessed-track scrollbar-thin inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-[12px] p-[3px]"
            aria-label="Studio Workspace Tabs"
          >
            {studioTabs.map((tab) => {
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
                    setViewportScrolled(false);
                  }}
                  className={[
                    "inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-[9px] px-3.5 py-1.5 text-[13px] font-medium transition",
                    active
                      ? "mode-tab-active"
                      : "text-ink-secondary hover:text-ink",
                  ].join(" ")}
                >
                  {isGenThis ? (
                    <Loader2 className="h-3 w-3 animate-spin text-accent" />
                  ) : cached ? (
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        cached.is_stale ? "bg-warn" : "bg-aligned"
                      }`}
                      title={cached.is_stale ? t.tabCachedStale : t.tabCachedFresh}
                    />
                  ) : null}
                  <span>{tab.label}</span>
                </button>
              );
            })}
          </nav>

          {/* Right Single-Line Context Actions (History + New Chat / Back to Ask) */}
          <div className="flex shrink-0 items-center justify-end lg:w-[180px]">
            {activeTab === "ask" ? (
              <AskToolbarActions
                conversations={kbConversations}
                activeConvId={activeConvId}
                hasMessages={messages.length > 0}
                onSelectConv={(id) => void handleSelectConv(id)}
                onNewConv={() => void handleNewConv()}
                onDeleteConv={(id) => void handleDeleteConv(id)}
                onExportConversation={handleExportConversation}
              />
            ) : (
              <button
                type="button"
                onClick={() => {
                  setActiveTab("ask");
                  setCitationAnchor(null);
                }}
                className="inline-flex items-center gap-1 whitespace-nowrap rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-accent transition hover:bg-ink/[0.045] dark:hover:bg-white/[0.06]"
              >
                <span>{t.backToAsk}</span>
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        </div>
      )}

      {/* ==================== 3. Single Scrollable Main Viewport ==================== */}
      {initialLoading || !activeKB || docs.length === 0 ? (
        <main className="scrollbar-thin flex-1 overflow-y-auto px-4 py-10 md:px-6">
          <div className="mx-auto w-full max-w-[960px]">
            {initialLoading ? (
              <div className="mx-auto max-w-2xl space-y-4 py-8">
                <div className="h-6 w-48 animate-pulse rounded-lg bg-subtle" />
                <div className="h-44 animate-pulse rounded-xl bg-subtle/60" />
              </div>
            ) : !activeKB ? (
              /* Onboarding: No KB yet */
              <div className="ceramic-card mx-auto mt-10 max-w-lg rounded-[16px] p-10 text-center">
                <div className="mx-auto mb-4 flex h-12 w-12 items-center justify-center">
                  <BrandLogo className="h-10 w-10 rounded-xl" />
                </div>
                <h1 className="text-[22px] font-semibold tracking-[-0.02em] text-ink">
                  {t.welcomeTitle}
                </h1>
                <p className="mt-2 text-[13.5px] leading-relaxed text-ink-secondary">
                  {t.welcomeDesc}
                </p>
                <button
                  type="button"
                  onClick={() => {
                    setKbFormName("");
                    setKbFormDesc("");
                    setKbModalMode("create");
                  }}
                  className="sapphire-enamel mt-6 inline-flex items-center gap-2 rounded-xl px-5 py-2.5 text-sm font-medium"
                >
                  <FolderPlus className="h-4 w-4" />
                  <span>{t.createFirstKB}</span>
                </button>
              </div>
            ) : (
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
                  "ceramic-card mx-auto mt-8 max-w-2xl rounded-[16px] border-2 border-dashed p-12 text-center transition",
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
                <h2 className="text-lg font-semibold text-ink">{t.emptyKBTitle(activeKB.name)}</h2>
                <p className="mt-1.5 text-[13.5px] text-ink-secondary">{t.emptyKBDesc}</p>
                <div className="mt-6 flex flex-wrap items-center justify-center gap-2.5">
                  <button
                    type="button"
                    disabled={uploading}
                    onClick={() => quickAddFileRef.current?.click()}
                    className="sapphire-enamel inline-flex items-center gap-2 rounded-xl px-5 py-2.5 text-sm font-medium disabled:opacity-50"
                  >
                    <Plus className="h-4 w-4" />
                    <span>{uploading ? t.uploadingBtn : t.uploadMultiBtn}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleOpenFeishuImport()}
                    className="inline-flex items-center gap-2 rounded-xl border border-line bg-surface px-4 py-2.5 text-sm font-medium text-ink transition hover:border-accent-border hover:bg-accent-soft/25 dark:bg-[#252529]"
                  >
                    <FeishuLogo className="h-4 w-4" />
                    <span>{locale === "zh" ? "从飞书导入" : "Import from Feishu"}</span>
                  </button>
                </div>
              </div>
            )}
          </div>
        </main>
      ) : (
        <>
          {/* ==================== 3. Middle Scroll Area (cleanly stops above bottom footer) ==================== */}
          <main
            onScroll={(e) => setViewportScrolled(e.currentTarget.scrollTop > 8)}
            className="scrollbar-thin min-h-0 flex-1 overflow-y-auto pb-6"
          >
            {activeTab === "ask" ? (
              <AskView
                kbName={activeKB.name}
                docs={docs}
                scopedDocIds={scopedDocIds}
                deliverables={deliverables}
                messages={messages}
                streaming={askStreaming}
                liveScope={askLiveScope}
                activeToolLabel={activeToolLabel}
                activeCitationId={citationAnchor?.instanceId}
                onQuickPrompt={(p) => void handleSendAsk(p)}
                onSubmitHero={(text, overrideDocIds) => void handleSendAsk(text, overrideDocIds)}
                onStop={askStreaming ? handleStopStream : undefined}
                onJumpDeliverable={(kind) => {
                  setActiveTab(kind);
                  setCitationAnchor(null);
                  setViewportScrolled(false);
                }}
                onCitationClick={handleCitationClick}
                onOpenSources={() => setSourcesOpen(true)}
                onPreviewDoc={(docId, title) => handlePreviewDoc(docId, title)}
              />
            ) : (
              /* Deliverable View: Full vertical space (NO bottom input bar) */
              <div className="mx-auto w-full max-w-[960px] px-4 pt-3 pb-10 md:px-6">
                <DeliverablePanel
                  kind={activeTab}
                  kbName={activeKB.name}
                  docs={docs}
                  scopedDocIds={scopedDocIds}
                  deliverable={deliverables[activeTab]}
                  generating={generatingKind === activeTab}
                  liveScope={delivLiveScope}
                  progressChars={delivProgressChars}
                  activeCitationId={citationAnchor?.instanceId}
                  onGenerate={(instr) => void handleGenerateDeliverable(activeTab, instr)}
                  onExportMD={handleExportDeliverable}
                  onCitationClick={handleCitationClick}
                  onOpenSources={() => setSourcesOpen(true)}
                  onPreviewDoc={(docId, title) => handlePreviewDoc(docId, title)}
                />
              </div>
            )}
          </main>

          {/* ==================== 4. Independent shrink-0 Bottom Composer Footer (Active Chat Only) ==================== */}
          {activeTab === "ask" && messages.length > 0 && (
            <div className="shrink-0 bg-surface/95 pt-2 pb-4 backdrop-blur-sm dark:bg-[#141416] dark:backdrop-blur-none">
              <div className="mx-auto w-full max-w-[840px] px-6">
                <BottomScopeBar
                  activeTab="ask"
                  variant="dock"
                  docs={docs}
                  scopedDocIds={scopedDocIds}
                  busy={isBusy}
                  disabled={!activeKB || docs.length === 0}
                  onSubmit={handleBottomSubmit}
                  onStop={isBusy ? handleStopStream : undefined}
                />
              </div>
            </div>
          )}
        </>
      )}

      {/* ==================== 5. Global Popovers, Right-Anchored Citation Card, Drawers & Modals ==================== */}
      {/* Ultra-wide (>= 1500px) independent right-edge citation card — never squeezes the centered 840px column */}
      {useRightMarginCitation && citationAnchor && (
        <aside
          className="fixed right-6 top-[104px] z-30 w-[310px]"
          aria-label={t.citationTitleAria(citationAnchor.citation.marker)}
        >
          <CitationCard
            key={`${citationAnchor.citation.doc_id}-${citationAnchor.citation.marker}-${citationAnchor.instanceId}`}
            citation={citationAnchor.citation}
            doc={docs.find((d) => d.id === citationAnchor.citation.doc_id)}
            onClose={() => setCitationAnchor(null)}
            onOpenSection={handleOpenSectionFromCitation}
            className="animate-pop-in"
          />
        </aside>
      )}

      {/* Narrower screens (< 1500px) or Deliverable views fall back to anchored floating Popover */}
      <CitationPopover
        anchor={useRightMarginCitation ? null : citationAnchor}
        doc={
          citationAnchor ? docs.find((d) => d.id === citationAnchor.citation.doc_id) : undefined
        }
        onClose={() => setCitationAnchor(null)}
        onOpenSection={handleOpenSectionFromCitation}
      />

      <SectionReaderDrawer
        target={readerTarget}
        onClose={() => setReaderTarget(null)}
        onDocReparsed={() => {
          if (activeKbId) {
            void Promise.all([loadDocsForKB(activeKbId, true), loadKBsAndConvs()]);
          }
        }}
      />

      {activeKB && (
        <SourcesDrawer
          open={sourcesOpen}
          kbId={activeKB.id}
          kbName={activeKB.name}
          docs={docs}
          scopedDocIds={scopedDocIds}
          uploading={uploading}
          feishuState={feishuStatus?.state}
          onClose={() => setSourcesOpen(false)}
          onChangeScope={handleChangeScope}
          onUploadFiles={handleUploadFiles}
          onOpenFeishuImport={() => void handleOpenFeishuImport()}
          onSyncDoc={handleSyncFeishuDoc}
          onDeleteDoc={handleDeleteDoc}
          onRetryDoc={handleRetryDoc}
          onPreviewSection={(docId, title, secNo) => {
            setSourcesOpen(false);
            handlePreviewDoc(docId, title, secNo);
          }}
        />
      )}

      <ConnectorsModal
        open={connectorsOpen}
        feishuStatus={feishuStatus}
        onClose={() => setConnectorsOpen(false)}
        onStatusUpdated={(next) => setFeishuStatus(next)}
      />

      {activeKB && (
        <FeishuImportModal
          open={feishuImportOpen}
          kbId={activeKB.id}
          kbName={activeKB.name}
          onClose={() => setFeishuImportOpen(false)}
          onImported={async () => {
            setFeishuImportOpen(false);
            await Promise.all([loadDocsForKB(activeKB.id), loadKBsAndConvs()]);
            setSourcesOpen(true);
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
            className="animate-pop-in w-full max-w-md rounded-2xl border border-line bg-surface p-6 shadow-float dark:bg-[#1C1C20]"
            onClick={(e) => e.stopPropagation()}
          >
            <h2 className="text-[16px] font-bold text-ink">
              {kbModalMode === "rename" ? t.kbModalRenameTitle : t.kbModalCreateTitle}
            </h2>
            <p className="mt-0.5 text-xs text-ink-muted">{t.kbModalDesc}</p>
            <form onSubmit={(e) => void handleCreateOrRenameKB(e)} className="mt-4 space-y-3.5">
              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  {t.kbNameLabel}
                </label>
                <input
                  type="text"
                  autoFocus
                  value={kbFormName}
                  onChange={(e) => setKbFormName(e.target.value)}
                  placeholder={t.kbNamePlaceholder}
                  className="w-full rounded-xl border border-line bg-subtle/40 px-3 py-2 text-sm text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-ink-secondary">
                  {t.kbIntroLabel}
                </label>
                <textarea
                  rows={2}
                  value={kbFormDesc}
                  onChange={(e) => setKbFormDesc(e.target.value)}
                  placeholder={t.kbIntroPlaceholder}
                  className="w-full resize-none rounded-xl border border-line bg-subtle/40 px-3 py-2 text-xs text-ink outline-none focus:border-accent focus:bg-surface dark:bg-[#141416] dark:focus:bg-[#141416]"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setKbModalMode(null)}
                  className="rounded-xl border border-line px-4 py-2 text-xs font-medium text-ink-secondary hover:bg-subtle"
                >
                  {t.cancel}
                </button>
                <button
                  type="submit"
                  disabled={kbSaving}
                  className="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-accent-fg shadow-card hover:bg-accent-hover disabled:opacity-50"
                >
                  {kbSaving ? t.saving : kbModalMode === "rename" ? t.save : t.create}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
