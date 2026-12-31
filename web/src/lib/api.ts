import type {
  ChatMessage,
  ChatStreamCallbacks,
  Citation,
  ConnectionTestResult,
  ConnectorInfo,
  Conversation,
  Deliverable,
  DeliverableKind,
  DeliverablesListResponse,
  DeliverableStreamCallbacks,
  DocSection,
  DocumentItem,
  EvalDataset,
  EvalRun,
  FeishuImportItemPayload,
  FeishuImportResponse,
  FeishuLoginSession,
  FeishuNode,
  FeishuSpace,
  FeishuStatus,
  FeishuSyncResponse,
  KnowledgeBase,
  ModelFormPayload,
  ModelView,
  ScopeMeta,
  SearchResponse,
  ToolTraceItem,
  TraceListResponse,
  TraceRecord,
} from "@/types";

const TOKEN_STORAGE_KEY = "payabase_access_token";

export class APIError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export function getAccessToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) ?? "";
}

export function setAccessToken(token: string): void {
  const trimmed = token.trim();
  if (trimmed) {
    localStorage.setItem(TOKEN_STORAGE_KEY, trimmed);
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

function authHeaders(extra?: Record<string, string>): Record<string, string> {
  const headers: Record<string, string> = { ...(extra ?? {}) };
  const token = getAccessToken();
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  return headers;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = authHeaders(
    init?.body && !(init.body instanceof FormData)
      ? { "Content-Type": "application/json" }
      : undefined
  );
  const resp = await fetch(path, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) },
  });

  const text = await resp.text();
  let parsed: { data?: T; error?: string } = {};
  if (text) {
    try {
      parsed = JSON.parse(text) as { data?: T; error?: string };
    } catch {
      if (!resp.ok) {
        throw new APIError(resp.status, text.slice(0, 200));
      }
    }
  }
  if (!resp.ok) {
    throw new APIError(resp.status, parsed.error || `请求失败 (HTTP ${resp.status})`);
  }
  return parsed.data as T;
}

async function consumeSSE(
  resp: Response,
  onEvent: (eventName: string, data: unknown) => void
): Promise<void> {
  if (!resp.body) {
    throw new Error("浏览器不支持流式响应");
  }
  const reader = resp.body.getReader();
  const decoder = new TextDecoder("utf-8");
  let buffer = "";
  let currentEvent = "message";

  const processLine = (rawLine: string) => {
    const line = rawLine.replace(/\r$/, "");
    if (line === "") {
      currentEvent = "message";
      return;
    }
    if (line.startsWith("event:")) {
      currentEvent = line.slice(6).trim();
      return;
    }
    if (!line.startsWith("data:")) return;
    const dataStr = line.slice(5).trim();
    if (!dataStr) return;

    let parsed: unknown;
    try {
      parsed = JSON.parse(dataStr);
    } catch {
      return;
    }
    onEvent(currentEvent, parsed);
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop() ?? "";
      for (const line of lines) processLine(line);
    }
    if (buffer.trim()) {
      for (const line of buffer.split("\n")) processLine(line);
    }
  } finally {
    reader.releaseLock();
  }
}

export const api = {
  // ===== Knowledge Bases =====
  listKBs: () => request<KnowledgeBase[]>("/api/kbs"),
  getKB: (kbId: string) => request<KnowledgeBase>(`/api/kbs/${encodeURIComponent(kbId)}`),
  createKB: (payload: { name: string; description: string }) =>
    request<KnowledgeBase>("/api/kbs", { method: "POST", body: JSON.stringify(payload) }),
  updateKB: (kbId: string, payload: { name: string; description: string }) =>
    request<KnowledgeBase>(`/api/kbs/${encodeURIComponent(kbId)}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteKB: (kbId: string) =>
    request<{ deleted: string }>(`/api/kbs/${encodeURIComponent(kbId)}`, { method: "DELETE" }),

  // ===== Documents =====
  listDocs: (kbId: string, q = "") => {
    const params = q.trim() ? `?q=${encodeURIComponent(q.trim())}` : "";
    return request<DocumentItem[]>(`/api/kbs/${encodeURIComponent(kbId)}/docs${params}`);
  },
  getDoc: (kbId: string, docId: string) =>
    request<DocumentItem>(`/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}`),
  fetchDocRawBlob: async (kbId: string, docId: string, signal?: AbortSignal): Promise<Blob> => {
    const resp = await fetch(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}/raw`,
      { headers: authHeaders(), signal }
    );
    if (!resp.ok) {
      let msg = `加载原文件失败 (HTTP ${resp.status})`;
      try {
        const errObj = (await resp.json()) as { error?: string };
        if (errObj.error) msg = errObj.error;
      } catch {
        // ignore non-JSON body
      }
      throw new APIError(resp.status, msg);
    }
    return resp.blob();
  },
  getDocSections: (kbId: string, docId: string, sectionNo?: number, window = 0) => {
    const qs = sectionNo ? `?section_no=${sectionNo}&window=${window}` : "";
    return request<DocSection[]>(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}/sections${qs}`
    );
  },
  uploadDoc: async (
    kbId: string,
    file: File
  ): Promise<{
    data: DocumentItem;
    meta: {
      duplicate: boolean;
      queued?: boolean;
      retried?: boolean;
      latency_ms: number;
      engine_used?: string;
      auto_note?: string;
    };
  }> => {
    const form = new FormData();
    form.append("file", file);
    const resp = await fetch(`/api/kbs/${encodeURIComponent(kbId)}/docs`, {
      method: "POST",
      headers: authHeaders(),
      body: form,
    });
    const json = (await resp.json()) as {
      data?: DocumentItem;
      meta?: {
        duplicate: boolean;
        queued?: boolean;
        retried?: boolean;
        latency_ms: number;
        engine_used?: string;
        auto_note?: string;
      };
      error?: string;
    };
    if (!resp.ok || !json.data) {
      throw new APIError(resp.status, json.error || `上传失败 (HTTP ${resp.status})`);
    }
    const isQueued = resp.status === 202 || json.meta?.queued === true;
    return {
      data: json.data,
      meta: {
        duplicate: json.meta?.duplicate ?? false,
        queued: isQueued,
        retried: json.meta?.retried,
        latency_ms: json.meta?.latency_ms ?? 0,
        engine_used: json.meta?.engine_used,
        auto_note: json.meta?.auto_note,
      },
    };
  },
  deleteDoc: (kbId: string, docId: string) =>
    request<{ deleted: string }>(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}`,
      { method: "DELETE" }
    ),
  reparseDoc: async (
    kbId: string,
    docId: string
  ): Promise<{
    data: DocumentItem;
    meta: {
      asset_count?: number;
      queued?: boolean;
      pdf_mode?: string;
      engine_used?: string;
      auto_note?: string;
      latency_ms: number;
    };
  }> => {
    const resp = await fetch(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}/reparse`,
      { method: "POST", headers: authHeaders() }
    );
    const json = (await resp.json()) as {
      data?: DocumentItem;
      meta?: {
        asset_count?: number;
        queued?: boolean;
        pdf_mode?: string;
        engine_used?: string;
        auto_note?: string;
        latency_ms: number;
      };
      error?: string;
    };
    if (!resp.ok || !json.data) {
      throw new APIError(resp.status, json.error || `重新解析失败 (HTTP ${resp.status})`);
    }
    const isQueued = resp.status === 202 || json.meta?.queued === true;
    return {
      data: json.data,
      meta: {
        ...(json.meta ?? { latency_ms: 0 }),
        queued: isQueued,
      },
    };
  },
  searchKB: (kbId: string, query: string, limit = 10, docId = "") =>
    request<SearchResponse>(`/api/kbs/${encodeURIComponent(kbId)}/search`, {
      method: "POST",
      body: JSON.stringify({ query, limit, doc_id: docId }),
    }),

  // ===== Connectors & Feishu Knowledge Base Import =====
  listConnectors: () => request<ConnectorInfo[]>("/api/connectors"),
  getFeishuStatus: (sessionId = "") => {
    const qs = sessionId.trim() ? `?session_id=${encodeURIComponent(sessionId.trim())}` : "";
    return request<FeishuStatus>(`/api/connectors/feishu/status${qs}`);
  },
  startFeishuLogin: () =>
    request<FeishuLoginSession>("/api/connectors/feishu/login", { method: "POST" }),
  logoutFeishu: () =>
    request<{ logged_out: boolean }>("/api/connectors/feishu/logout", { method: "POST" }),
  listFeishuSpaces: () => request<FeishuSpace[]>("/api/connectors/feishu/spaces"),
  listFeishuSpaceNodes: (
    spaceId: string,
    opts?: { kbId?: string; spaceName?: string; parentNodeToken?: string }
  ) => {
    const q = new URLSearchParams();
    if (opts?.kbId) q.set("kb_id", opts.kbId);
    if (opts?.spaceName) q.set("space_name", opts.spaceName);
    if (opts?.parentNodeToken) q.set("parent_node_token", opts.parentNodeToken);
    const suffix = q.toString();
    return request<FeishuNode[]>(
      `/api/connectors/feishu/spaces/${encodeURIComponent(spaceId)}/nodes${suffix ? `?${suffix}` : ""}`
    );
  },
  searchFeishuDocs: (query: string, kbId = "") => {
    const q = new URLSearchParams();
    q.set("q", query);
    if (kbId) q.set("kb_id", kbId);
    return request<FeishuNode[]>(`/api/connectors/feishu/search?${q.toString()}`);
  },
  importFeishuDocs: (kbId: string, items: FeishuImportItemPayload[]) =>
    request<FeishuImportResponse>(`/api/kbs/${encodeURIComponent(kbId)}/import/feishu`, {
      method: "POST",
      body: JSON.stringify({ items }),
    }),
  syncFeishuDoc: (kbId: string, docId: string) =>
    request<FeishuSyncResponse>(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}/sync`,
      { method: "POST" }
    ),

  // ===== Studio Deliverables =====
  listDeliverables: (kbId: string, docIds?: string[]) => {
    const qs =
      docIds && docIds.length > 0 ? `?doc_ids=${encodeURIComponent(docIds.join(","))}` : "";
    return request<DeliverablesListResponse>(
      `/api/kbs/${encodeURIComponent(kbId)}/deliverables${qs}`
    );
  },

  deleteDeliverable: (kbId: string, kind: DeliverableKind) =>
    request<{ deleted: string }>(
      `/api/kbs/${encodeURIComponent(kbId)}/deliverables/${encodeURIComponent(kind)}`,
      { method: "DELETE" }
    ),

  generateDeliverableStream: async (
    kbId: string,
    kind: DeliverableKind,
    payload: { doc_ids?: string[]; model_id?: string; instruction?: string },
    callbacks: DeliverableStreamCallbacks,
    signal?: AbortSignal
  ): Promise<void> => {
    const resp = await fetch(
      `/api/kbs/${encodeURIComponent(kbId)}/deliverables/${encodeURIComponent(kind)}/generate`,
      {
        method: "POST",
        headers: authHeaders({
          "Content-Type": "application/json",
          Accept: "text/event-stream",
        }),
        body: JSON.stringify(payload),
        signal,
      }
    );

    if (!resp.ok) {
      let msg = `生成失败 (HTTP ${resp.status})`;
      try {
        const errObj = (await resp.json()) as { error?: string };
        if (errObj.error) msg = errObj.error;
      } catch {
        // ignore
      }
      throw new APIError(resp.status, msg);
    }

    await consumeSSE(resp, (event, parsed) => {
      switch (event) {
        case "scope":
          callbacks.onScope?.(parsed as ScopeMeta);
          break;
        case "progress": {
          const obj = parsed as { chars?: number };
          callbacks.onProgress?.(obj.chars ?? 0);
          break;
        }
        case "deliverable":
          callbacks.onDeliverable?.(parsed as Deliverable);
          break;
        case "error": {
          const obj = parsed as { message?: string };
          callbacks.onError?.(obj.message ?? "生成成品时发生错误");
          break;
        }
      }
    });
  },

  // ===== Models =====
  listModels: () => request<ModelView[]>("/api/models"),
  createModel: (payload: ModelFormPayload) =>
    request<ModelView>("/api/models", { method: "POST", body: JSON.stringify(payload) }),
  updateModel: (modelId: string, payload: ModelFormPayload) =>
    request<ModelView>(`/api/models/${encodeURIComponent(modelId)}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteModel: (modelId: string) =>
    request<{ deleted: string }>(`/api/models/${encodeURIComponent(modelId)}`, {
      method: "DELETE",
    }),
  setDefaultModel: (modelId: string) =>
    request<ModelView>(`/api/models/${encodeURIComponent(modelId)}/default`, { method: "PUT" }),
  testSavedModel: (modelId: string) =>
    request<ConnectionTestResult>(`/api/models/${encodeURIComponent(modelId)}/test`, {
      method: "POST",
    }),
  testInlineModel: (payload: ModelFormPayload) =>
    request<ConnectionTestResult>("/api/models/test", {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  // ===== Conversations & Streaming Chat (Ask Tab) =====
  listConversations: () => request<Conversation[]>("/api/conversations"),
  createConversation: (payload: { title?: string; kb_id?: string; model_id?: string }) =>
    request<Conversation>("/api/conversations", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  getConversation: (convId: string) =>
    request<{ conversation: Conversation; messages: ChatMessage[] }>(
      `/api/conversations/${encodeURIComponent(convId)}`
    ),

  // ===== Call Traces (M1) =====
  listTraces: (params?: {
    kind?: "ask" | "deliverable" | "";
    kb_id?: string;
    conversation_id?: string;
    limit?: number;
    offset?: number;
  }) => {
    const q = new URLSearchParams();
    if (params?.kind) q.set("kind", params.kind);
    if (params?.kb_id) q.set("kb_id", params.kb_id);
    if (params?.conversation_id) q.set("conversation_id", params.conversation_id);
    if (params?.limit !== undefined) q.set("limit", String(params.limit));
    if (params?.offset !== undefined) q.set("offset", String(params.offset));
    const suffix = q.toString();
    return request<TraceListResponse>(`/api/traces${suffix ? `?${suffix}` : ""}`);
  },
  getTrace: (traceId: string) =>
    request<TraceRecord>(`/api/traces/${encodeURIComponent(traceId)}`),

  // ===== Benchmarks & Datasets (eval/bench) =====
  listEvalDatasets: () => request<{ datasets: EvalDataset[] }>("/api/eval/datasets"),
  createEvalDataset: (dataset: Partial<EvalDataset> & { name: string; cases: EvalDataset["cases"] }) =>
    request<EvalDataset>("/api/eval/datasets", { method: "POST", body: JSON.stringify(dataset) }),
  listEvalRuns: (params?: { dataset_id?: string; limit?: number }) => {
    const q = new URLSearchParams();
    if (params?.dataset_id) q.set("dataset_id", params.dataset_id);
    if (params?.limit !== undefined) q.set("limit", String(params.limit));
    const suffix = q.toString();
    return request<{ runs: EvalRun[] }>(`/api/eval/runs${suffix ? `?${suffix}` : ""}`);
  },
  createEvalRun: (payload: { dataset_id: string; model_id: string; model_label?: string; level?: "full" | "fts_only" }) =>
    request<EvalRun>("/api/eval/runs", { method: "POST", body: JSON.stringify(payload) }),
  updateConversation: (
    convId: string,
    payload: { title?: string; kb_id?: string; model_id?: string }
  ) =>
    request<Conversation>(`/api/conversations/${encodeURIComponent(convId)}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    }),
  deleteConversation: (convId: string) =>
    request<{ deleted: string }>(`/api/conversations/${encodeURIComponent(convId)}`, {
      method: "DELETE",
    }),

  streamChat: async (
    convId: string,
    payload: { message: string; kb_id?: string; doc_ids?: string[]; model_id?: string },
    callbacks: ChatStreamCallbacks,
    signal?: AbortSignal
  ): Promise<void> => {
    const resp = await fetch(`/api/conversations/${encodeURIComponent(convId)}/chat`, {
      method: "POST",
      headers: authHeaders({ "Content-Type": "application/json", Accept: "text/event-stream" }),
      body: JSON.stringify(payload),
      signal,
    });

    if (!resp.ok) {
      let msg = `对话请求失败 (HTTP ${resp.status})`;
      try {
        const errObj = (await resp.json()) as { error?: string };
        if (errObj.error) msg = errObj.error;
      } catch {
        // ignore
      }
      throw new APIError(resp.status, msg);
    }

    await consumeSSE(resp, (event, parsed) => {
      switch (event) {
        case "scope":
          callbacks.onScope?.(parsed as ScopeMeta);
          break;
        case "tool_start": {
          const obj = parsed as { tool?: string; args?: string };
          callbacks.onToolStart?.(obj.tool ?? "", obj.args ?? "");
          break;
        }
        case "tool_end":
          callbacks.onToolEnd?.(parsed as ToolTraceItem);
          break;
        case "answer_reset": {
          const obj = parsed as { note?: string };
          callbacks.onAnswerReset?.(obj.note ?? "");
          break;
        }
        case "delta": {
          const obj = parsed as { content?: string };
          if (obj.content) callbacks.onDelta?.(obj.content);
          break;
        }
        case "citations":
          callbacks.onCitations?.(Array.isArray(parsed) ? (parsed as Citation[]) : []);
          break;
        case "done":
          callbacks.onDone?.(
            parsed as {
              message_id: string;
              latency_ms: number;
              fast_path: boolean;
              scope_meta?: ScopeMeta;
              trace_id?: string;
              trace?: TraceRecord;
            }
          );
          break;
        case "error": {
          const obj = parsed as { message?: string };
          callbacks.onError?.(obj.message ?? "生成回答时发生错误");
          break;
        }
      }
    });
  },
};
