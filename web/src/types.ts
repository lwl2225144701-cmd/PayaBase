export interface KnowledgeBase {
  id: string;
  name: string;
  description: string;
  doc_count: number;
  total_chars: number;
  created_at: string;
  updated_at: string;
}

export interface OutlineItem {
  section_no: number;
  heading: string;
  level: number;
  start_line: number;
  end_line: number;
  char_count: number;
}

export interface DocumentItem {
  id: string;
  kb_id: string;
  title: string;
  file_type: string;
  file_size: number;
  content_hash: string;
  content_md?: string;
  outline: OutlineItem[];
  char_count: number;
  section_count: number;
  created_at: string;
}

export interface DocSection {
  id: number;
  doc_id: string;
  kb_id: string;
  section_no: number;
  heading: string;
  level: number;
  start_line: number;
  end_line: number;
  content: string;
  char_count: number;
}

export interface SearchHit {
  section_id: number;
  doc_id: string;
  doc_title: string;
  kb_id: string;
  section_no: number;
  heading: string;
  start_line: number;
  end_line: number;
  snippet: string;
  score: number;
}

export interface SearchResponse {
  query: string;
  kb_id: string;
  hits: SearchHit[];
  total: number;
  latency_ms: number;
}

export interface ModelView {
  id: string;
  label: string;
  provider: "openai_compatible" | "ollama";
  base_url: string;
  model_name: string;
  source: "saved" | "ollama";
  has_api_key: boolean;
  is_default: boolean;
  timeout_sec: number;
}

export interface ModelFormPayload {
  label: string;
  provider: "openai_compatible" | "ollama";
  base_url: string;
  api_key?: string;
  model_name: string;
  is_default?: boolean;
  timeout_sec?: number;
}

export interface ConnectionTestResult {
  ok: boolean;
  message: string;
  latency_ms: number;
}

export interface Conversation {
  id: string;
  kb_id: string;
  model_id: string;
  title: string;
  message_count: number;
  created_at: string;
  updated_at: string;
}

export interface ToolTraceItem {
  tool: string;
  args?: Record<string, unknown>;
  summary: string;
  duration_ms: number;
}

export interface Citation {
  marker: string;
  doc_id: string;
  doc_title: string;
  section_no: number;
  heading: string;
  start_line: number;
  end_line: number;
  snippet: string;
}

export interface ChatMessage {
  id: string;
  conversation_id: string;
  role: "user" | "assistant";
  content: string;
  tool_trace: ToolTraceItem[];
  citations: Citation[];
  latency_ms: number;
  created_at: string;
  fast_path?: boolean;
}

export interface ChatStreamCallbacks {
  onToolStart?: (tool: string, args: string) => void;
  onToolEnd?: (item: ToolTraceItem) => void;
  onDelta?: (content: string) => void;
  onCitations?: (citations: Citation[]) => void;
  onDone?: (meta: { message_id: string; latency_ms: number; fast_path: boolean }) => void;
  onError?: (message: string) => void;
}
