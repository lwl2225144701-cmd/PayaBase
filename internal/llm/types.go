package llm

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	ProviderOpenAICompatible = "openai_compatible"
	ProviderOllama           = "ollama"
)

// ModelConfig carries resolved connection credentials for a single LLM invocation.
type ModelConfig struct {
	Provider  string
	BaseURL   string
	APIKey    string
	ModelName string
	SessionID string // Optional stable conversation/task ID for routing & prompt-cache locality
	Timeout   time.Duration
}

// Message is a provider-agnostic chat message (system/user/assistant/tool).
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall represents a single function invocation requested by the LLM.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON object string
}

// ToolDef defines a callable tool exposed to the LLM.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Usage is provider-reported token usage for one streaming model turn.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Reported         bool
}

// ChatResult is the completed output of one streaming LLM turn, plus metrics
// that callers may persist as part of a trace.
type ChatResult struct {
	Content    string
	ToolCalls  []ToolCall
	Usage      Usage
	TTFTMS     int64
	DurationMS int64
}

// DeltaFunc receives streamed text tokens as they arrive from the provider.
type DeltaFunc func(delta string) error

// Client abstracts LLM streaming and connectivity testing for testability.
type Client interface {
	ChatStream(ctx context.Context, cfg ModelConfig, messages []Message, tools []ToolDef, onDelta DeltaFunc) (*ChatResult, error)
	TestConnection(ctx context.Context, cfg ModelConfig) error
}

// NormalizeProvider validates and canonicalizes a provider identifier.
func NormalizeProvider(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai", "openai_compatible", "openai-compatible":
		return ProviderOpenAICompatible, nil
	case "ollama":
		return ProviderOllama, nil
	default:
		return "", fmt.Errorf("不支持的模型供应商: %q（仅支持 openai_compatible / ollama）", raw)
	}
}

// ValidateBaseURL checks that baseURL is a well-formed http/https endpoint.
func ValidateBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", fmt.Errorf("base_url 不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("base_url 格式无效，需为 http:// 或 https:// 开头")
	}
	return trimmed, nil
}
