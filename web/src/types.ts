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

export type PDFParserMode = "builtin" | "mineru" | "vlm";

export interface PDFParserSettings {
  mode: PDFParserMode;
  endpoint: string;
  model_name: string;
  max_pages: number;
  timeout_sec: number;
  has_api_key: boolean;
  pdf_renderer: string;
}

export interface PDFParserSettingsPayload {
  mode: PDFParserMode;
  endpoint: string;
  api_key?: string;
  model_name: string;
  max_pages: number;
  timeout_sec: number;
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

export interface ScopeMeta {
  scoped_docs: number;
  total_docs: number;
  scoped_doc_ids?: string[];
  scoped_doc_titles?: string[];
  fts_ms: number;
  fast_path: boolean;
}

export interface ChatMessage {
  id: string;
  conversation_id: string;
  role: "user" | "assistant";
  content: string;
  tool_trace: ToolTraceItem[];
  citations: Citation[];
  scope_meta?: ScopeMeta;
  latency_ms: number;
  created_at: string;
  fast_path?: boolean;
}

export interface ChatStreamCallbacks {
  onScope?: (meta: ScopeMeta) => void;
  onToolStart?: (tool: string, args: string) => void;
  onToolEnd?: (item: ToolTraceItem) => void;
  onAnswerReset?: (note: string) => void;
  onDelta?: (content: string) => void;
  onCitations?: (citations: Citation[]) => void;
  onDone?: (meta: {
    message_id: string;
    latency_ms: number;
    fast_path: boolean;
    scope_meta?: ScopeMeta;
  }) => void;
  onError?: (message: string) => void;
}

// ==================== Studio Deliverables ====================

export type DeliverableKind =
  | "conflict_matrix"
  | "key_rules"
  | "one_page_brief"
  | "flashcards";

export type StudioTab = DeliverableKind | "ask";

export interface ConflictMatrixRow {
  topic: string;
  values: string[];
  status: "conflict" | "aligned" | "gap";
  impact: string;
}

export interface ConflictMatrixPayload {
  title: string;
  summary: string;
  columns: string[];
  rows: ConflictMatrixRow[];
}

export interface KeyRuleItem {
  rule: string;
  threshold: string;
  severity: "must" | "recommended" | "exception";
  detail: string;
  exception?: string;
}

export interface KeyRuleGroup {
  category: string;
  rules: KeyRuleItem[];
}

export interface KeyRulesPayload {
  title: string;
  summary: string;
  groups: KeyRuleGroup[];
}

export interface BriefMetric {
  label: string;
  value: string;
  citation?: string;
}

export interface BriefSection {
  heading: string;
  bullets: string[];
}

export interface OnePageBriefPayload {
  title: string;
  tldr: string;
  metrics: BriefMetric[];
  sections: BriefSection[];
  risks: string[];
  next_steps: string[];
}

export interface FlashcardItem {
  tag: string;
  question: string;
  answer: string;
  key_point?: string;
}

export interface FlashcardsPayload {
  title: string;
  summary: string;
  cards: FlashcardItem[];
}

export interface Deliverable {
  id: string;
  kb_id: string;
  kind: DeliverableKind;
  title: string;
  format: "json" | "markdown";
  content?: unknown;
  markdown_text: string;
  citations: Citation[];
  scoped_doc_ids: string[];
  scoped_doc_count: number;
  total_doc_count: number;
  source_signature: string;
  is_stale: boolean;
  fts_ms: number;
  latency_ms: number;
  model_label: string;
  instruction?: string;
  created_at: string;
  updated_at: string;
}

export interface DeliverablesListResponse {
  deliverables: Deliverable[];
  current_signature: string;
  total_docs: number;
  in_scope_docs: number;
}

export interface DeliverableStreamCallbacks {
  onScope?: (meta: ScopeMeta) => void;
  onProgress?: (chars: number) => void;
  onDeliverable?: (d: Deliverable) => void;
  onError?: (message: string) => void;
}
