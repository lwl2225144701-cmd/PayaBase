// Package trace defines and serves PayaBase's lightweight, local-only call traces.
package trace

import (
	"time"

	"github.com/google/uuid"
)

const (
	KindAsk         = "ask"
	KindDeliverable = "deliverable"

	StatusOK       = "ok"
	StatusError    = "error"
	StatusCanceled = "canceled"

	SpanStatusOK      = "ok"
	SpanStatusSkipped = "skipped"
	SpanStatusError   = "error"

	SpanScope     = "scope"
	SpanFTS       = "fts"
	SpanRead      = "read"
	SpanLLM       = "llm"
	SpanCiteCheck = "cite_check"
)

// Span is one timed step in a trace. M1 always emits the same five spans in order.
type Span struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	DurationMS int64  `json:"duration_ms"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
}

// Citation is one registered source excerpt shown in evidence and citation
// verification cards. It mirrors the public citation shape used by the app.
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

// Trace is the persisted record of one Ask turn or one deliverable generation.
type Trace struct {
	ID                        string     `json:"id"`
	Kind                      string     `json:"kind"`
	KBID                      string     `json:"kb_id"`
	ConversationID            string     `json:"conversation_id,omitempty"`
	MessageID                 string     `json:"message_id,omitempty"`
	Label                     string     `json:"label"`
	ModelLabel                string     `json:"model_label"`
	Status                    string     `json:"status"`
	ErrorMessage              string     `json:"error_message,omitempty"`
	TotalMS                   int64      `json:"total_ms"`
	TTFTMS                    int64      `json:"ttft_ms"`
	LLMCalls                  int        `json:"llm_calls"`
	InputTokens               int        `json:"input_tokens"`
	OutputTokens              int        `json:"output_tokens"`
	TotalTokens               int        `json:"total_tokens"`
	UsageReported             bool       `json:"usage_reported"`
	CitationCount             int        `json:"citation_count"`
	HallucinatedCitationCount int        `json:"hallucinated_citation_count"`
	ToolRounds                int        `json:"tool_rounds"`
	FastPath                  bool       `json:"fast_path"`
	Spans                     []Span     `json:"spans"`
	Citations                 []Citation `json:"citations"`
	Evidence                  []Citation `json:"evidence"`
	CreatedAt                 time.Time  `json:"created_at"`
}

// NewID returns a fresh opaque trace ID.
func NewID() string { return uuid.NewString() }

// NewSpans returns the fixed five M1 spans, all zeroed and in display order.
func NewSpans() []Span {
	return []Span{
		{Key: SpanScope, Label: "圈定范围", Status: SpanStatusOK},
		{Key: SpanFTS, Label: "FTS5 检索", Status: SpanStatusOK},
		{Key: SpanRead, Label: "读取章节", Status: SpanStatusOK},
		{Key: SpanLLM, Label: "模型推理", Status: SpanStatusOK},
		{Key: SpanCiteCheck, Label: "引用校验", Status: SpanStatusOK},
	}
}

// SetSpan updates one span by key. Unknown keys are ignored.
func SetSpan(spans []Span, key string, durationMS int64, status, detail string) {
	for i := range spans {
		if spans[i].Key != key {
			continue
		}
		spans[i].DurationMS = durationMS
		if status != "" {
			spans[i].Status = status
		}
		spans[i].Detail = detail
		return
	}
}
