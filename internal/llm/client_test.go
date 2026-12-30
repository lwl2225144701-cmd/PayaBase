package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEncryptDecryptAPIKey(t *testing.T) {
	key := bytes.Repeat([]byte{0xAB}, 32)

	// Empty plaintext -> nil ciphertext
	encEmpty, err := EncryptAPIKey(key, "")
	if err != nil || encEmpty != nil {
		t.Fatalf("empty encrypt = (%v, %v)", encEmpty, err)
	}
	decEmpty, err := DecryptAPIKey(key, nil)
	if err != nil || decEmpty != "" {
		t.Fatalf("empty decrypt = (%q, %v)", decEmpty, err)
	}

	// Round trip
	secret := "sk-live-test-1234567890"
	cipher1, err := EncryptAPIKey(key, secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	cipher2, err := EncryptAPIKey(key, secret)
	if err != nil {
		t.Fatalf("encrypt 2: %v", err)
	}
	if bytes.Equal(cipher1, cipher2) {
		t.Error("expected unique random nonce per encryption")
	}

	plain, err := DecryptAPIKey(key, cipher1)
	if err != nil || plain != secret {
		t.Fatalf("decrypt = (%q, %v), want %q", plain, err, secret)
	}

	// Tampered ciphertext must fail authentication
	tampered := append([]byte(nil), cipher1...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := DecryptAPIKey(key, tampered); err == nil {
		t.Error("expected error on tampered ciphertext")
	}
}

func TestOpenAISSEStreamingAndChunkedToolCalls(t *testing.T) {
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`data: {"choices":[{"delta":{"content":"你好，"}}]}`,
			`data: {"choices":[{"delta":{"content":"世界！"}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"search_","arguments":"{\"query\":"}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"kb","arguments":"\"报销\"}"}}]}}]}`,
			`data: [DONE]`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "%s\n\n", c)
			flusher.Flush()
		}
	}))
	defer srv.Close()

	client := NewHTTPClient()
	var deltas []string
	res, err := client.ChatStream(
		context.Background(),
		ModelConfig{
			Provider:  ProviderOpenAICompatible,
			BaseURL:   srv.URL + "/v1",
			APIKey:    "sk-abc",
			ModelName: "deepseek-chat",
			Timeout:   10 * time.Second,
		},
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		func(d string) error {
			deltas = append(deltas, d)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("ChatStream failed: %v", err)
	}
	if authHeader != "Bearer sk-abc" {
		t.Errorf("unexpected auth header: %q", authHeader)
	}
	if strings.Join(deltas, "") != "你好，世界！" || res.Content != "你好，世界！" {
		t.Errorf("unexpected streamed content: %q (deltas=%v)", res.Content, deltas)
	}
	if len(res.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(res.ToolCalls))
	}
	tc := res.ToolCalls[0]
	if tc.ID != "call_1" || tc.Name != "search_kb" || tc.Arguments != `{"query":"报销"}` {
		t.Errorf("unexpected assembled tool call: %+v", tc)
	}
}

func TestOllamaNDJSONStreamingAndDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen2.5:7b","size":4000000000}]}`))
		case "/api/chat":
			w.Header().Set("Content-Type", "application/x-ndjson")
			flusher := w.(http.Flusher)
			time.Sleep(15 * time.Millisecond)
			lines := []string{
				`{"message":{"role":"assistant","content":"本地"},"done":false}`,
				`{"message":{"role":"assistant","content":"流式响应"},"done":false}`,
				`{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"search_kb","arguments":{"query":"年假"}}}]},"done":true,"prompt_eval_count":12,"eval_count":5}`,
			}
			for _, l := range lines {
				fmt.Fprintln(w, l)
				flusher.Flush()
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	disc := NewOllamaDiscoverer(srv.URL)
	models := disc.ListModels(context.Background())
	if len(models) != 1 || models[0].Name != "qwen2.5:7b" {
		t.Fatalf("unexpected discovered models: %+v", models)
	}

	client := NewHTTPClient()
	var got strings.Builder
	res, err := client.ChatStream(
		context.Background(),
		ModelConfig{
			Provider:  ProviderOllama,
			BaseURL:   srv.URL + "/v1", // verifies /v1 stripping
			ModelName: "qwen2.5:7b",
		},
		[]Message{{Role: "user", Content: "test"}},
		nil,
		func(d string) error {
			got.WriteString(d)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("ollama ChatStream failed: %v", err)
	}
	if got.String() != "本地流式响应" || len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "search_kb" {
		t.Errorf("unexpected ollama result: content=%q tools=%+v", res.Content, res.ToolCalls)
	}
	if !res.Usage.Reported || res.Usage.PromptTokens != 12 || res.Usage.CompletionTokens != 5 || res.Usage.TotalTokens != 17 {
		t.Errorf("unexpected ollama usage: %+v", res.Usage)
	}
	if res.TTFTMS < 5 {
		t.Errorf("expected positive ollama TTFT, got %dms", res.TTFTMS)
	}
}

func TestStreamCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n")
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := NewHTTPClient()
	_, err := client.ChatStream(
		ctx,
		ModelConfig{Provider: ProviderOpenAICompatible, BaseURL: srv.URL, ModelName: "m"},
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		func(d string) error {
			cancel()
			return nil
		},
	)
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
}

func TestOpenCodeSessionHeaderAndUserAgent(t *testing.T) {
	req1, _ := http.NewRequest(http.MethodPost, "https://opencode.ai/inference/go/openai/v1/chat/completions", nil)
	applyOpenAIHeaders(req1, ModelConfig{
		BaseURL:   "https://opencode.ai/inference/go/openai/v1",
		APIKey:    "sk-oc",
		SessionID: "conv-123",
	})
	if got := req1.Header.Get("User-Agent"); got != payaBaseUserAgent {
		t.Errorf("User-Agent = %q, want %q", got, payaBaseUserAgent)
	}
	if got := req1.Header.Get("x-opencode-session"); got != "ses_conv-123" {
		t.Errorf("x-opencode-session = %q, want %q", got, "ses_conv-123")
	}

	req2, _ := http.NewRequest(http.MethodPost, "https://api.deepseek.com/v1/chat/completions", nil)
	applyOpenAIHeaders(req2, ModelConfig{
		BaseURL:   "https://api.deepseek.com/v1",
		APIKey:    "sk-ds",
		SessionID: "conv-123",
	})
	if got := req2.Header.Get("User-Agent"); got != payaBaseUserAgent {
		t.Errorf("User-Agent = %q, want %q", got, payaBaseUserAgent)
	}
	if got := req2.Header.Get("x-opencode-session"); got != "" {
		t.Errorf("non-opencode host should not receive x-opencode-session, got %q", got)
	}
}

func TestOpenAIStreamReportsRealUsageAndTTFT(t *testing.T) {
	var includeUsage bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if opts, ok := body["stream_options"].(map[string]any); ok {
			includeUsage = opts["include_usage"] == true
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		time.Sleep(15 * time.Millisecond)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":11,\"completion_tokens\":7,\"total_tokens\":18}}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer srv.Close()

	client := NewHTTPClient()
	res, err := client.ChatStream(
		context.Background(),
		ModelConfig{Provider: ProviderOpenAICompatible, BaseURL: srv.URL, ModelName: "m"},
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !includeUsage {
		t.Error("expected stream_options.include_usage=true in the request")
	}
	if !res.Usage.Reported || res.Usage.PromptTokens != 11 || res.Usage.CompletionTokens != 7 || res.Usage.TotalTokens != 18 {
		t.Errorf("unexpected usage: %+v", res.Usage)
	}
	if res.TTFTMS < 5 || res.DurationMS < 5 {
		t.Errorf("expected positive TTFT/duration, got ttft=%d duration=%d", res.TTFTMS, res.DurationMS)
	}
}

func TestOpenAIStreamOptionsRejectedFallback(t *testing.T) {
	calls := 0
	sawOptions := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["stream_options"]; ok {
			sawOptions = true
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"unknown field stream_options"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fallback ok\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	client := NewHTTPClient()
	res, err := client.ChatStream(
		context.Background(),
		ModelConfig{Provider: ProviderOpenAICompatible, BaseURL: srv.URL, ModelName: "m"},
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("fallback should succeed: %v", err)
	}
	if !sawOptions || calls != 2 {
		t.Fatalf("expected first request with stream_options then one retry, sawOptions=%v calls=%d", sawOptions, calls)
	}
	if res.Content != "fallback ok" {
		t.Errorf("unexpected content %q", res.Content)
	}
	if res.Usage.Reported {
		t.Errorf("usage should be marked unreported after fallback: %+v", res.Usage)
	}
}
