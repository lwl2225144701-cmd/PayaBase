package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const payaBaseUserAgent = "PayaBase/2.0"

func isOpenCodeHost(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai")
}

func formatOpenCodeSessionID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = fmt.Sprintf("probe_%d", time.Now().UnixNano())
	}
	if strings.HasPrefix(s, "ses_") {
		return s
	}
	return "ses_" + s
}

func applyOpenAIHeaders(req *http.Request, cfg ModelConfig) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", payaBaseUserAgent)
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if isOpenCodeHost(cfg.BaseURL) {
		req.Header.Set("x-opencode-session", formatOpenCodeSessionID(cfg.SessionID))
	}
}

// HTTPClient is a pooled, context-aware streaming client for OpenAI-compatible and Ollama APIs.
type HTTPClient struct {
	httpClient  *http.Client
	localClient *http.Client
}

// NewHTTPClient creates a shared LLM HTTP client with connection pooling.
func NewHTTPClient() *HTTPClient {
	cloudTransport := http.DefaultTransport.(*http.Transport).Clone()
	cloudTransport.MaxIdleConns = 32
	cloudTransport.MaxIdleConnsPerHost = 16
	cloudTransport.IdleConnTimeout = 90 * time.Second

	localTransport := cloudTransport.Clone()
	localTransport.Proxy = nil // Avoid Clash/system proxy hijacking localhost Ollama.

	return &HTTPClient{
		httpClient:  &http.Client{Transport: cloudTransport},
		localClient: &http.Client{Transport: localTransport},
	}
}

func (c *HTTPClient) clientFor(baseURL string) *http.Client {
	lower := strings.ToLower(baseURL)
	if strings.Contains(lower, "://localhost") || strings.Contains(lower, "://127.0.0.1") {
		return c.localClient
	}
	return c.httpClient
}

// ChatStream executes one streaming LLM turn with optional tool definitions.
// Client cancellation via ctx immediately aborts the upstream HTTP stream.
func (c *HTTPClient) ChatStream(
	ctx context.Context,
	cfg ModelConfig,
	messages []Message,
	tools []ToolDef,
	onDelta DeltaFunc,
) (result *ChatResult, err error) {
	started := time.Now()
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	provider, err := NormalizeProvider(cfg.Provider)
	if err != nil {
		return nil, err
	}
	baseURL, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	cfg.Provider = provider
	cfg.BaseURL = baseURL

	if provider == ProviderOllama {
		result, err = c.chatStreamOllama(reqCtx, cfg, messages, tools, onDelta)
	} else {
		result, err = c.chatStreamOpenAI(reqCtx, cfg, messages, tools, onDelta)
	}
	if result != nil {
		result.DurationMS = time.Since(started).Milliseconds()
	}
	return result, err
}

// TestConnection performs a fast minimal probe against the model endpoint.
func (c *HTTPClient) TestConnection(ctx context.Context, cfg ModelConfig) error {
	probeTimeout := 15 * time.Second
	if cfg.Timeout > 0 && cfg.Timeout < probeTimeout {
		probeTimeout = cfg.Timeout
	}
	cfg.Timeout = probeTimeout

	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	provider, err := NormalizeProvider(cfg.Provider)
	if err != nil {
		return err
	}
	baseURL, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return err
	}
	cfg.Provider = provider
	cfg.BaseURL = baseURL

	if provider == ProviderOllama {
		_, err := c.chatStreamOllama(
			probeCtx,
			cfg,
			[]Message{{Role: "user", Content: "ping"}},
			nil,
			nil,
		)
		return err
	}

	// Non-streaming minimal request for OpenAI-compatible providers.
	payload := map[string]any{
		"model":       cfg.ModelName,
		"messages":    []map[string]string{{"role": "user", "content": "ping"}},
		"max_tokens":  8,
		"temperature": 0,
		"stream":      false,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := openAIChatEndpoint(cfg.BaseURL)
	req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	applyOpenAIHeaders(req, cfg)

	resp, err := c.clientFor(cfg.BaseURL).Do(req)
	if err != nil {
		return fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

// ==================== OpenAI-Compatible Streaming ====================

func openAIChatEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(trimmed, "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

func (c *HTTPClient) chatStreamOpenAI(
	ctx context.Context,
	cfg ModelConfig,
	messages []Message,
	tools []ToolDef,
	onDelta DeltaFunc,
) (*ChatResult, error) {
	wireMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		entry := map[string]any{
			"role":    m.Role,
			"content": m.Content,
		}
		if m.Role == "tool" && m.ToolCallID != "" {
			entry["tool_call_id"] = m.ToolCallID
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			tcs := make([]map[string]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				tcs = append(tcs, map[string]any{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": args,
					},
				})
			}
			entry["tool_calls"] = tcs
			if m.Content == "" {
				entry["content"] = nil
			}
		}
		wireMsgs = append(wireMsgs, entry)
	}

	payload := map[string]any{
		"model":          cfg.ModelName,
		"messages":       wireMsgs,
		"stream":         true,
		"temperature":    0.2,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(tools) > 0 {
		wireTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			wireTools = append(wireTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		payload["tools"] = wireTools
	}

	res, err := c.doOpenAIStream(ctx, cfg, payload, onDelta)
	if err != nil && isStreamOptionsRejected(err) {
		// Some OpenAI-compatible gateways reject stream_options. Retry once
		// without it so answers keep working, with usage marked as unreported.
		delete(payload, "stream_options")
		return c.doOpenAIStream(ctx, cfg, payload, onDelta)
	}
	return res, err
}

type httpStatusError struct {
	status int
	body   string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("模型接口返回 HTTP %d: %s", e.status, e.body)
}

func isStreamOptionsRejected(err error) bool {
	var statusErr *httpStatusError
	if !errors.As(err, &statusErr) || statusErr.status != http.StatusBadRequest {
		return false
	}
	body := strings.ToLower(statusErr.body)
	return strings.Contains(body, "stream_options") || strings.Contains(body, "include_usage")
}

func (c *HTTPClient) doOpenAIStream(
	ctx context.Context,
	cfg ModelConfig,
	payload map[string]any,
	onDelta DeltaFunc,
) (*ChatResult, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIChatEndpoint(cfg.BaseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	applyOpenAIHeaders(req, cfg)
	req.Header.Set("Accept", "text/event-stream")

	started := time.Now()
	resp, err := c.clientFor(cfg.BaseURL).Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求模型失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, &httpStatusError{status: resp.StatusCode, body: strings.TrimSpace(string(errBody))}
	}
	return parseOpenAISSE(resp.Body, onDelta, started)
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func parseOpenAISSE(body io.Reader, onDelta DeltaFunc, started time.Time) (*ChatResult, error) {
	reader := bufio.NewReaderSize(body, 64*1024)
	var contentBuf strings.Builder
	tcMap := make(map[int]*ToolCall)
	var usage Usage
	var firstTokenAt time.Time
	markFirst := func() {
		if firstTokenAt.IsZero() {
			firstTokenAt = time.Now()
		}
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("读取流式响应失败: %w", err)
		}

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if data == "[DONE]" {
				break
			}
			if data != "" {
				var chunk openAIStreamChunk
				if jsonErr := json.Unmarshal([]byte(data), &chunk); jsonErr == nil {
					if chunk.Usage != nil {
						u := chunk.Usage
						total := u.TotalTokens
						if total == 0 {
							total = u.PromptTokens + u.CompletionTokens
						}
						usage = Usage{
							PromptTokens:     u.PromptTokens,
							CompletionTokens: u.CompletionTokens,
							TotalTokens:      total,
							Reported:         true,
						}
					}
					for _, choice := range chunk.Choices {
						if choice.Delta.Content != "" {
							markFirst()
							contentBuf.WriteString(choice.Delta.Content)
							if onDelta != nil {
								if cbErr := onDelta(choice.Delta.Content); cbErr != nil {
									return nil, cbErr
								}
							}
						}
						if len(choice.Delta.ToolCalls) > 0 {
							markFirst()
						}
						for _, tc := range choice.Delta.ToolCalls {
							acc, ok := tcMap[tc.Index]
							if !ok {
								acc = &ToolCall{}
								tcMap[tc.Index] = acc
							}
							if tc.ID != "" {
								acc.ID = tc.ID
							}
							if tc.Function.Name != "" {
								acc.Name += tc.Function.Name
							}
							if tc.Function.Arguments != "" {
								acc.Arguments += tc.Function.Arguments
							}
						}
					}
				}
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}
	}

	toolCalls := finalizeToolCalls(tcMap)
	res := &ChatResult{
		Content:   contentBuf.String(),
		ToolCalls: toolCalls,
		Usage:     usage,
	}
	if !firstTokenAt.IsZero() {
		res.TTFTMS = firstTokenAt.Sub(started).Milliseconds()
	}
	return res, nil
}

func finalizeToolCalls(tcMap map[int]*ToolCall) []ToolCall {
	if len(tcMap) == 0 {
		return nil
	}
	indices := make([]int, 0, len(tcMap))
	for idx := range tcMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	out := make([]ToolCall, 0, len(indices))
	for i, idx := range indices {
		tc := *tcMap[idx]
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("call_%d", i+1)
		}
		if strings.TrimSpace(tc.Arguments) == "" {
			tc.Arguments = "{}"
		}
		out = append(out, tc)
	}
	return out
}

// ==================== Ollama Native Streaming ====================

func ollamaChatEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	trimmed = strings.TrimSuffix(trimmed, "/v1")
	if strings.HasSuffix(trimmed, "/api/chat") {
		return trimmed
	}
	return trimmed + "/api/chat"
}

func (c *HTTPClient) chatStreamOllama(
	ctx context.Context,
	cfg ModelConfig,
	messages []Message,
	tools []ToolDef,
	onDelta DeltaFunc,
) (*ChatResult, error) {
	wireMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		entry := map[string]any{
			"role":    m.Role,
			"content": m.Content,
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			tcs := make([]map[string]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				var argMap map[string]any
				if err := json.Unmarshal([]byte(tc.Arguments), &argMap); err != nil || argMap == nil {
					argMap = map[string]any{}
				}
				tcs = append(tcs, map[string]any{
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": argMap,
					},
				})
			}
			entry["tool_calls"] = tcs
		}
		wireMsgs = append(wireMsgs, entry)
	}

	payload := map[string]any{
		"model":    cfg.ModelName,
		"messages": wireMsgs,
		"stream":   true,
		"options":  map[string]any{"temperature": 0.2},
	}
	if len(tools) > 0 {
		wireTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			wireTools = append(wireTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		payload["tools"] = wireTools
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaChatEndpoint(cfg.BaseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	started := time.Now()
	resp, err := c.clientFor(cfg.BaseURL).Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 Ollama 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("Ollama 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	return parseOllamaNDJSON(resp.Body, onDelta, started)
}

type ollamaStreamChunk struct {
	Message struct {
		Content   string `json:"content"`
		ToolCalls []struct {
			Function struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"message"`
	Done            bool   `json:"done"`
	Error           string `json:"error"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
}

func parseOllamaNDJSON(body io.Reader, onDelta DeltaFunc, started time.Time) (*ChatResult, error) {
	reader := bufio.NewReaderSize(body, 64*1024)
	var contentBuf strings.Builder
	var toolCalls []ToolCall
	var usage Usage
	var firstTokenAt time.Time
	markFirst := func() {
		if firstTokenAt.IsZero() {
			firstTokenAt = time.Now()
		}
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("读取 Ollama 流失败: %w", err)
		}

		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			var chunk ollamaStreamChunk
			if jsonErr := json.Unmarshal([]byte(trimmed), &chunk); jsonErr == nil {
				if chunk.Error != "" {
					return nil, fmt.Errorf("Ollama 错误: %s", chunk.Error)
				}
				if chunk.Message.Content != "" {
					markFirst()
					contentBuf.WriteString(chunk.Message.Content)
					if onDelta != nil {
						if cbErr := onDelta(chunk.Message.Content); cbErr != nil {
							return nil, cbErr
						}
					}
				}
				for _, tc := range chunk.Message.ToolCalls {
					markFirst()
					argJSON, _ := json.Marshal(tc.Function.Arguments)
					if len(argJSON) == 0 || string(argJSON) == "null" {
						argJSON = []byte("{}")
					}
					toolCalls = append(toolCalls, ToolCall{
						ID:        fmt.Sprintf("call_ollama_%d", len(toolCalls)+1),
						Name:      tc.Function.Name,
						Arguments: string(argJSON),
					})
				}
				if chunk.PromptEvalCount > 0 || chunk.EvalCount > 0 {
					usage = Usage{
						PromptTokens:     chunk.PromptEvalCount,
						CompletionTokens: chunk.EvalCount,
						TotalTokens:      chunk.PromptEvalCount + chunk.EvalCount,
						Reported:         true,
					}
				}
				if chunk.Done {
					break
				}
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}
	}

	res := &ChatResult{
		Content:   contentBuf.String(),
		ToolCalls: toolCalls,
		Usage:     usage,
	}
	if !firstTokenAt.IsZero() {
		res.TTFTMS = firstTokenAt.Sub(started).Milliseconds()
	}
	return res, nil
}
