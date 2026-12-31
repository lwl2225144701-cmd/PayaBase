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

export type ParseStatus = "pending" | "parsing" | "ready" | "failed";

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
  parse_status?: ParseStatus;
  parse_progress?: string;
  parse_error?: string;
  parse_engine?: string;
  source_type?: "upload" | "feishu" | "notion" | string;
  source_uri?: string;
  source_meta_json?: string;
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
  trace?: TraceRecord;
}

export interface TraceSpan {
  key: string;
  label: string;
  duration_ms: number;
  status: "ok" | "skipped" | "error" | string;
  detail?: string;
}

export interface TraceRecord {
  id: string;
  kind: "ask" | "deliverable" | string;
  kb_id: string;
  conversation_id?: string;
  message_id?: string;
  label: string;
  model_label: string;
  status: "ok" | "error" | "canceled" | string;
  error_message?: string;
  total_ms: number;
  ttft_ms: number;
  llm_calls: number;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
  usage_reported: boolean;
  citation_count: number;
  hallucinated_citation_count: number;
  tool_rounds: number;
  fast_path: boolean;
  spans: TraceSpan[];
  citations?: Citation[];
  evidence?: Citation[];
  created_at: string;
}

export interface TraceListResponse {
  traces: TraceRecord[];
  total: number;
  limit: number;
  offset: number;
}

// ==================== Benchmarks & Datasets ====================

export interface EvalExpectedSection {
  doc_title: string;
  section_no: number;
}

export interface EvalCase {
  id: string;
  code: string;
  type: "Fact" | "Cross-Doc" | "Trap" | string;
  question: string;
  expected_sections: EvalExpectedSection[];
  required_facts: string[];
  expected_behavior: "answer" | "refuse" | string;
}

export interface EvalDataset {
  id: string;
  name: string;
  description: string;
  kb_id: string;
  cases: EvalCase[];
  created_at: string;
  updated_at: string;
}

export interface EvalExpectedSectionResult extends EvalExpectedSection {
  retrieved: boolean;
  retrieved_at_5: boolean;
}

export interface EvalFactResult {
  text: string;
  hit: boolean;
}

export interface EvalCaseItem {
  id: string;
  code: string;
  title: string;
  type: string;
  question: string;
  status: "PASS" | "FAIL" | string;
  passed: boolean;
  expected_sections: EvalExpectedSectionResult[];
  required_facts: EvalFactResult[];
  answer: string;
  citations: Citation[];
  evidence: Citation[];
  issues: string[];
  spans: TraceSpan[];
  trace_id: string;
  model_label: string;
  total_ms: number;
  ttft_ms: number;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
  llm_calls: number;
  tool_rounds: number;
  usage_reported: boolean;
  fast_path: boolean;
  hallucinated_count: number;
  citation_count: number;
  retrieval_only?: boolean;
}

export interface EvalRunMetrics {
  pass_rate: number;
  passed_n: number;
  total_n: number;
  grounded: number;
  blocked_n: number;
  fact_coverage: number;
  missed_facts_n: number;
  hit_rate: number;
  fts_ms: number;
  p95_ms: number;
}

export interface EvalRun {
  id: string;
  dataset_id: string;
  dataset_name: string;
  kb_id: string;
  model_id: string;
  model_label: string;
  status: string;
  error?: string;
  metrics: EvalRunMetrics;
  items: EvalCaseItem[];
  created_at: string;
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
    trace_id?: string;
    trace?: TraceRecord;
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

// ==================== Connectors (Feishu / Planned) ====================

export type ConnectorState = "connected" | "logged_out" | "not_installed" | "planned";

export interface ConnectorInfo {
  id: string;
  name: string;
  available: boolean;
  planned: boolean;
  state: ConnectorState;
  account_name?: string;
  app_id?: string;
  cli_path?: string;
  error?: string;
}

export interface FeishuLoginSession {
  session_id: string;
  status: "pending" | "completed" | "failed" | "expired";
  auth_url: string;
  user_code?: string;
  message?: string;
  expires_at: string;
  created_at: string;
}

export interface FeishuStatus {
  state: "connected" | "logged_out" | "not_installed";
  installed: boolean;
  logged_in: boolean;
  cli_path?: string;
  app_id?: string;
  brand?: string;
  account_name?: string;
  open_id?: string;
  token_status?: string;
  missing_scopes?: string[];
  install_command?: string;
  login_session?: FeishuLoginSession;
  error?: string;
}

export interface FeishuSpace {
  space_id: string;
  name: string;
  description?: string;
  space_type?: string;
  visibility?: string;
}

export interface FeishuNode {
  node_token: string;
  obj_token?: string;
  obj_type: string;
  title: string;
  space_id?: string;
  space_name?: string;
  parent_node_token?: string;
  has_child?: boolean;
  web_url?: string;
  updated_at?: string;
  summary?: string;
  source_uri: string;
  revision_id?: number;
  imported: boolean;
  has_update: boolean;
  local_doc_id?: string;
  local_revision_id?: number;
}

export interface FeishuSourceMeta {
  space_id?: string;
  space_name?: string;
  node_token?: string;
  obj_token?: string;
  obj_type?: string;
  web_url?: string;
  revision_id?: number;
  synced_at?: string;
}

export interface FeishuImportItemPayload {
  node_token: string;
  obj_token?: string;
  obj_type?: string;
  title: string;
  space_id?: string;
  space_name?: string;
  web_url?: string;
  source_uri?: string;
}

export interface FeishuImportItemResult {
  source_uri: string;
  title: string;
  status: "imported" | "updated" | "failed";
  revision_id?: number;
  asset_count?: number;
  document?: DocumentItem;
  error?: string;
}

export interface FeishuImportResponse {
  imported: number;
  updated: number;
  failed: number;
  items: FeishuImportItemResult[];
  latency_ms: number;
}

export interface FeishuSyncResponse {
  unchanged: boolean;
  revision_id: number;
  previous_revision_id: number;
  synced_at: string;
  asset_count?: number;
  document: DocumentItem;
  latency_ms: number;
}
