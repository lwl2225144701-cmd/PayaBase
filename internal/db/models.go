package db

import (
	"encoding/json"
	"time"
)

// KnowledgeBase represents a personal knowledge base container.
type KnowledgeBase struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	DocCount    int       `json:"doc_count"`
	TotalChars  int       `json:"total_chars"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// OutlineItem describes one natural section inside a document's table of contents.
type OutlineItem struct {
	SectionNo int    `json:"section_no"`
	Heading   string `json:"heading"`
	Level     int    `json:"level"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	CharCount int    `json:"char_count"`
}

const (
	ParseStatusPending = "pending"
	ParseStatusParsing = "parsing"
	ParseStatusReady   = "ready"
	ParseStatusFailed  = "failed"
)

const (
	SourceTypeUpload = "upload"
	SourceTypeFeishu = "feishu"
	SourceTypeNotion = "notion"
)

// Document represents a stored knowledge base document.
type Document struct {
	ID             string        `json:"id"`
	KBID           string        `json:"kb_id"`
	Title          string        `json:"title"`
	FileType       string        `json:"file_type"`
	FileSize       int64         `json:"file_size"`
	FilePath       string        `json:"-"`
	ContentHash    string        `json:"content_hash"`
	ContentMD      string        `json:"content_md,omitempty"`
	Outline        []OutlineItem `json:"outline"`
	CharCount      int           `json:"char_count"`
	SectionCount   int           `json:"section_count"`
	ParseStatus    string        `json:"parse_status"`
	ParseProgress  string        `json:"parse_progress"`
	ParseError     string        `json:"parse_error"`
	ParseEngine    string        `json:"parse_engine"`
	SourceType     string        `json:"source_type"`
	SourceURI      string        `json:"source_uri,omitempty"`
	SourceMetaJSON string        `json:"source_meta_json,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
}

// DocSection represents one natural structural section of a document.
type DocSection struct {
	ID        int64  `json:"id"`
	DocID     string `json:"doc_id"`
	KBID      string `json:"kb_id"`
	SectionNo int    `json:"section_no"`
	Heading   string `json:"heading"`
	Level     int    `json:"level"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Content   string `json:"content"`
	CharCount int    `json:"char_count"`
}

// SearchHit represents one FTS5/substring search match at section granularity.
type SearchHit struct {
	SectionID int64   `json:"section_id"`
	DocID     string  `json:"doc_id"`
	DocTitle  string  `json:"doc_title"`
	KBID      string  `json:"kb_id"`
	SectionNo int     `json:"section_no"`
	Heading   string  `json:"heading"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Snippet   string  `json:"snippet"`
	Content   string  `json:"-"`
	Score     float64 `json:"score"`
}

// LLMModel represents a persisted user-configured LLM provider/model.
type LLMModel struct {
	ID              string    `json:"id"`
	Label           string    `json:"label"`
	Provider        string    `json:"provider"` // openai_compatible | ollama
	BaseURL         string    `json:"base_url"`
	APIKeyEncrypted []byte    `json:"-"`
	HasAPIKey       bool      `json:"has_api_key"`
	ModelName       string    `json:"model_name"`
	IsDefault       bool      `json:"is_default"`
	TimeoutSec      int       `json:"timeout_sec"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Conversation represents a chat session optionally bound to a KB and preferred model.
type Conversation struct {
	ID           string    `json:"id"`
	KBID         string    `json:"kb_id"`
	ModelID      string    `json:"model_id"`
	Title        string    `json:"title"`
	MessageCount int       `json:"message_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ToolTraceItem records one tool invocation performed during an agentic turn.
type ToolTraceItem struct {
	Tool       string         `json:"tool"`
	Args       map[string]any `json:"args,omitempty"`
	Summary    string         `json:"summary"`
	DurationMS int64          `json:"duration_ms"`
}

// Citation represents one verified source evidence item referenced as [Sn] in an answer.
type Citation struct {
	Marker    string `json:"marker"`
	DocID     string `json:"doc_id"`
	DocTitle  string `json:"doc_title"`
	SectionNo int    `json:"section_no"`
	Heading   string `json:"heading"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Snippet   string `json:"snippet"`
}

// ScopeMeta records which documents participated in a turn and FTS5 verification timing.
type ScopeMeta struct {
	ScopedDocs      int      `json:"scoped_docs"`
	TotalDocs       int      `json:"total_docs"`
	ScopedDocIDs    []string `json:"scoped_doc_ids,omitempty"`
	ScopedDocTitles []string `json:"scoped_doc_titles,omitempty"`
	FTSMS           int64    `json:"fts_ms"`
	FastPath        bool     `json:"fast_path"`
}

// Message represents a persisted user or assistant turn in a conversation.
type Message struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	Role           string          `json:"role"` // user | assistant
	Content        string          `json:"content"`
	ToolTrace      []ToolTraceItem `json:"tool_trace"`
	Citations      []Citation      `json:"citations"`
	ScopeMeta      *ScopeMeta      `json:"scope_meta,omitempty"`
	LatencyMS      int64           `json:"latency_ms"`
	CreatedAt      time.Time       `json:"created_at"`
}

// FastPathSection carries a section with its parent document title for direct small-KB injection.
type FastPathSection struct {
	DocID     string
	DocTitle  string
	SectionNo int
	Heading   string
	StartLine int
	EndLine   int
	Content   string
}

// DeliverableKind identifies one of the 4 structured studio deliverables.
type DeliverableKind string

const (
	DeliverableConflictMatrix DeliverableKind = "conflict_matrix"
	DeliverableKeyRules       DeliverableKind = "key_rules"
	DeliverableOnePageBrief   DeliverableKind = "one_page_brief"
	DeliverableFlashcards     DeliverableKind = "flashcards"
)

// IsValidDeliverableKind validates a deliverable template identifier.
func IsValidDeliverableKind(kind string) bool {
	switch DeliverableKind(kind) {
	case DeliverableConflictMatrix, DeliverableKeyRules, DeliverableOnePageBrief, DeliverableFlashcards:
		return true
	default:
		return false
	}
}

// Deliverable represents a cached verifiable studio output snapshot for a KB.
type Deliverable struct {
	ID              string          `json:"id"`
	KBID            string          `json:"kb_id"`
	Kind            DeliverableKind `json:"kind"`
	Title           string          `json:"title"`
	Format          string          `json:"format"` // json | markdown
	Content         json.RawMessage `json:"content,omitempty"`
	MarkdownText    string          `json:"markdown_text"`
	Citations       []Citation      `json:"citations"`
	ScopedDocIDs    []string        `json:"scoped_doc_ids"`
	ScopedDocCount  int             `json:"scoped_doc_count"`
	TotalDocCount   int             `json:"total_doc_count"`
	SourceSignature string          `json:"source_signature"`
	IsStale         bool            `json:"is_stale"`
	FTSMS           int64           `json:"fts_ms"`
	LatencyMS       int64           `json:"latency_ms"`
	ModelLabel      string          `json:"model_label"`
	Instruction     string          `json:"instruction,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}
