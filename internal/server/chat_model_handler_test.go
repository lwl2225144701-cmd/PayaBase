package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"payabase/internal/config"
	"payabase/internal/db"
	"payabase/internal/llm"
)

func TestModelCRUDAndEndToEndSSEChat(t *testing.T) {
	// Fake OpenAI-compatible LLM server handling /v1/chat/completions (streaming + ping).
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if stream, _ := req["stream"].(bool); !stream {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"根据制度，年假为 \"}}]}\n\n")
		flusher.Flush()
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"10 天[S1]。\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer fakeLLM.Close()

	// Setup PayaBase server pointed at temp dir.
	tmpDir := t.TempDir()
	filesDir := filepath.Join(tmpDir, "files")
	_ = os.MkdirAll(filesDir, 0o755)
	store, err := db.Open(filepath.Join(tmpDir, "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        filepath.Join(tmpDir, "chat.db"),
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{0x42}, 32),
		CORSOrigins:   []string{"http://localhost:5173"},
		OllamaBaseURL: "http://127.0.0.1:1", // unreachable port so ollama discovery returns empty quickly
		MaxUploadSize: 10 << 20,
	}
	srv := New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)), WithOllamaDiscoverer(llm.NewOllamaDiscoverer("")))
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. Create saved model & test connectivity
	createModelPayload := fmt.Sprintf(`{
		"label": "测试 DeepSeek",
		"provider": "openai_compatible",
		"base_url": "%s/v1",
		"api_key": "sk-secret-key",
		"model_name": "deepseek-chat"
	}`, fakeLLM.URL)
	resp, err := client.Post(ts.URL+"/api/models", "application/json", strings.NewReader(createModelPayload))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create model failed: status=%v err=%v", resp.StatusCode, err)
	}
	rawModelBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(rawModelBytes), "sk-secret-key") {
		t.Fatal("API key plaintext leaked in create model response!")
	}
	var modelResp struct {
		Data ModelView `json:"data"`
	}
	_ = json.Unmarshal(rawModelBytes, &modelResp)
	modelID := modelResp.Data.ID
	if !modelResp.Data.IsDefault || !modelResp.Data.HasAPIKey {
		t.Errorf("first model should default=true & has_api_key=true: %+v", modelResp.Data)
	}

	// Test saved model connection
	resp, err = client.Post(ts.URL+"/api/models/"+modelID+"/test", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("test model failed: status=%v err=%v", resp.StatusCode, err)
	}
	var testResp struct {
		Data struct {
			OK bool `json:"ok"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&testResp)
	resp.Body.Close()
	if !testResp.Data.OK {
		t.Fatal("expected model connection test ok=true")
	}

	// 2. Create KB + upload small doc (triggers Fast Path)
	resp, _ = client.Post(ts.URL+"/api/kbs", "application/json", strings.NewReader(`{"name":"人事库"}`))
	var kbResp struct {
		Data db.KnowledgeBase `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&kbResp)
	resp.Body.Close()
	kbID := kbResp.Data.ID

	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("file", "hr.md")
	_, _ = fw.Write([]byte("# 假期规定\n\n正式员工每年享有 10 天带薪年假。\n"))
	_ = mw.Close()
	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/kbs/"+kbID+"/docs", &mb)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = client.Do(upReq)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload doc failed: status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// 3. Create conversation
	resp, err = client.Post(
		ts.URL+"/api/conversations",
		"application/json",
		strings.NewReader(fmt.Sprintf(`{"kb_id":%q,"model_id":%q}`, kbID, modelID)),
	)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation failed: status=%v err=%v", resp.StatusCode, err)
	}
	var convResp struct {
		Data db.Conversation `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&convResp)
	resp.Body.Close()
	convID := convResp.Data.ID

	// 4. Stream chat over SSE
	resp, err = client.Post(
		ts.URL+"/api/conversations/"+convID+"/chat",
		"application/json",
		strings.NewReader(`{"message":"年假有几天？"}`),
	)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("chat stream failed: status=%v err=%v", resp.StatusCode, err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}

	var streamedText strings.Builder
	var gotCitations []db.Citation
	gotDone := false

	scanner := bufio.NewScanner(resp.Body)
	curEvent := ""
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			curEvent = strings.TrimPrefix(line, "event: ")
			continue
		}
		if strings.HasPrefix(line, "data: ") {
			raw := strings.TrimPrefix(line, "data: ")
			switch curEvent {
			case "delta":
				var d map[string]string
				_ = json.Unmarshal([]byte(raw), &d)
				streamedText.WriteString(d["content"])
			case "citations":
				_ = json.Unmarshal([]byte(raw), &gotCitations)
			case "done":
				gotDone = true
			}
		}
	}

	if !gotDone {
		t.Fatal("SSE stream missing done event")
	}
	if streamedText.String() != "根据制度，年假为 10 天[S1]。" {
		t.Errorf("unexpected streamed text: %q", streamedText.String())
	}
	if len(gotCitations) != 1 || gotCitations[0].Marker != "S1" {
		t.Errorf("unexpected citations: %+v", gotCitations)
	}

	// 5. Verify conversation auto-titled & messages persisted cleanly
	resp, _ = client.Get(ts.URL + "/api/conversations/" + convID)
	var detailResp struct {
		Data struct {
			Conversation db.Conversation `json:"conversation"`
			Messages     []db.Message    `json:"messages"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&detailResp)
	resp.Body.Close()

	if detailResp.Data.Conversation.Title != "年假有几天？" {
		t.Errorf("expected auto-title '年假有几天？', got %q", detailResp.Data.Conversation.Title)
	}
	if len(detailResp.Data.Messages) != 2 || detailResp.Data.Messages[1].Role != "assistant" || len(detailResp.Data.Messages[1].Citations) != 1 {
		t.Errorf("unexpected persisted messages: %+v", detailResp.Data.Messages)
	}
}
