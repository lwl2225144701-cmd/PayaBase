package db

import "time"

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

// Document represents a stored knowledge base document.
type Document struct {
	ID           string        `json:"id"`
	KBID         string        `json:"kb_id"`
	Title        string        `json:"title"`
	FileType     string        `json:"file_type"`
	FileSize     int64         `json:"file_size"`
	FilePath     string        `json:"-"`
	ContentHash  string        `json:"content_hash"`
	ContentMD    string        `json:"content_md,omitempty"`
	Outline      []OutlineItem `json:"outline"`
	CharCount    int           `json:"char_count"`
	SectionCount int           `json:"section_count"`
	CreatedAt    time.Time     `json:"created_at"`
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

// Message represents a persisted user or assistant turn in a conversation.
type Message struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	Role           string          `json:"role"` // user | assistant
	Content        string          `json:"content"`
	ToolTrace      []ToolTraceItem `json:"tool_trace"`
	Citations      []Citation      `json:"citations"`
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
