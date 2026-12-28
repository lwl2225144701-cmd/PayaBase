import type {
  ChatMessage,
  ChatStreamCallbacks,
  Citation,
  ConnectionTestResult,
  Conversation,
  DocSection,
  DocumentItem,
  KnowledgeBase,
  ModelFormPayload,
  ModelView,
  SearchResponse,
  ToolTraceItem,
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
  const resp = await fetch(path, { ...init, headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) } });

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
  getDocSections: (kbId: string, docId: string, sectionNo?: number, window = 0) => {
    const qs = sectionNo ? `?section_no=${sectionNo}&window=${window}` : "";
    return request<DocSection[]>(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}/sections${qs}`
    );
  },
  uploadDoc: async (
    kbId: string,
    file: File
  ): Promise<{ data: DocumentItem; meta: { duplicate: boolean; latency_ms: number } }> => {
    const form = new FormData();
    form.append("file", file);
    const resp = await fetch(`/api/kbs/${encodeURIComponent(kbId)}/docs`, {
      method: "POST",
      headers: authHeaders(),
      body: form,
    });
    const json = (await resp.json()) as {
      data?: DocumentItem;
      meta?: { duplicate: boolean; latency_ms: number };
      error?: string;
    };
    if (!resp.ok || !json.data) {
      throw new APIError(resp.status, json.error || `上传失败 (HTTP ${resp.status})`);
    }
    return {
      data: json.data,
      meta: json.meta ?? { duplicate: false, latency_ms: 0 },
    };
  },
  deleteDoc: (kbId: string, docId: string) =>
    request<{ deleted: string }>(
      `/api/kbs/${encodeURIComponent(kbId)}/docs/${encodeURIComponent(docId)}`,
      { method: "DELETE" }
    ),
  searchKB: (kbId: string, query: string, limit = 10, docId = "") =>
    request<SearchResponse>(`/api/kbs/${encodeURIComponent(kbId)}/search`, {
      method: "POST",
      body: JSON.stringify({ query, limit, doc_id: docId }),
    }),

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

  // ===== Conversations & Streaming Chat =====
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
    payload: { message: string; kb_id?: string; model_id?: string },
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
        // ignore non-JSON error
      }
      throw new APIError(resp.status, msg);
    }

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
      if (!line.startsWith("data:")) {
        return;
      }
      const dataStr = line.slice(5).trim();
      if (!dataStr) return;

      let parsed: unknown;
      try {
        parsed = JSON.parse(dataStr);
      } catch {
        return;
      }

      switch (currentEvent) {
        case "tool_start": {
          const obj = parsed as { tool?: string; args?: string };
          callbacks.onToolStart?.(obj.tool ?? "", obj.args ?? "");
          break;
        }
        case "tool_end": {
          callbacks.onToolEnd?.(parsed as ToolTraceItem);
          break;
        }
        case "delta": {
          const obj = parsed as { content?: string };
          if (obj.content) callbacks.onDelta?.(obj.content);
          break;
        }
        case "citations": {
          callbacks.onCitations?.(Array.isArray(parsed) ? (parsed as Citation[]) : []);
          break;
        }
        case "done": {
          callbacks.onDone?.(
            parsed as { message_id: string; latency_ms: number; fast_path: boolean }
          );
          break;
        }
        case "error": {
          const obj = parsed as { message?: string };
          callbacks.onError?.(obj.message ?? "生成回答时发生错误");
          break;
        }
      }
    };

    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split("\n");
        buffer = lines.pop() ?? "";
        for (const line of lines) {
          processLine(line);
        }
      }
      if (buffer.trim()) {
        for (const line of buffer.split("\n")) {
          processLine(line);
        }
      }
    } finally {
      reader.releaseLock();
    }
  },
};
