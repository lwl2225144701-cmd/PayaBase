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
	"sync/atomic"
	"testing"

	"payabase/internal/config"
	"payabase/internal/db"
	"payabase/internal/llm"
)

func uploadTestDoc(t *testing.T, client *http.Client, baseURL, kbID, filename, content string) db.Document {
	t.Helper()
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(content))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/kbs/"+kbID+"/docs", &mb)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload %s failed: %d %s", filename, resp.StatusCode, string(body))
	}
	var out struct {
		Data db.Document `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func TestDeliverablesLifecycleStaleSignatureAndFallback(t *testing.T) {
	var mode atomic.Int32 // 0 = valid JSON conflict_matrix, 1 = malformed JSON markdown fallback, 2 = scoped chat

	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		var content string
		switch mode.Load() {
		case 0:
			content = "```json\n" + `{
				"title": "Cross-Document Conflict Matrix",
				"summary": "Detected 1 throughput conflict across gateway docs.",
				"columns": ["Spec_v2.md", "SLA.md"],
				"rows": [
					{
						"topic": "Target Throughput & QPS",
						"values": ["Baseline peak at 500 QPS [S1]", "Minimum 800 QPS guarantee [S2]"],
						"status": "conflict",
						"impact": "300 QPS mismatch between spec and SLA."
					},
					{
						"topic": "Encryption",
						"values": ["AES-256 required [S1]", "AES-256 or higher [S2]"],
						"status": "aligned",
						"impact": "Consistent baseline."
					}
				]
			}` + "\n```"
		case 1:
			content = "## 规则摘要（非 JSON 降级输出）\n\n- 峰值吞吐要求 500 QPS [S1]，必须满足加密标准。"
		case 2:
			content = "仅看所选文档：Spec 基线为 500 QPS [S1]。"
		}

		chunk, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"delta": map[string]string{"content": content}},
			},
		})
		fmt.Fprintf(w, "data: %s\n\n", chunk)
		flusher.Flush()
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer fakeLLM.Close()

	tmpDir := t.TempDir()
	filesDir := filepath.Join(tmpDir, "files")
	_ = os.MkdirAll(filesDir, 0o755)
	store, err := db.Open(filepath.Join(tmpDir, "deliverable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        filepath.Join(tmpDir, "deliverable.db"),
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{0x11}, 32),
		CORSOrigins:   []string{"http://localhost:5173"},
		OllamaBaseURL: "http://127.0.0.1:1",
		MaxUploadSize: 10 << 20,
	}
	srv := New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)), WithOllamaDiscoverer(llm.NewOllamaDiscoverer("")))
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Create model
	modelPayload := fmt.Sprintf(`{
		"label": "DeepSeek-V3",
		"provider": "openai_compatible",
		"base_url": "%s/v1",
		"api_key": "sk-test",
		"model_name": "deepseek-chat"
	}`, fakeLLM.URL)
	resp, err := client.Post(ts.URL+"/api/models", "application/json", strings.NewReader(modelPayload))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create model failed: %v", err)
	}
	resp.Body.Close()

	// Create KB and upload 2 docs
	resp, _ = client.Post(ts.URL+"/api/kbs", "application/json", strings.NewReader(`{"name":"Q4_Gateway_RFP"}`))
	var kbResp struct {
		Data db.KnowledgeBase `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&kbResp)
	resp.Body.Close()
	kbID := kbResp.Data.ID

	doc1 := uploadTestDoc(t, client, ts.URL, kbID, "Spec_v2.md", "# Throughput\nSpecifies baseline peak at 500 QPS.\nAES-256 required.")
	doc2 := uploadTestDoc(t, client, ts.URL, kbID, "SLA.md", "# SLA Guarantee\nDemands minimum 800 QPS operational guarantee.\nAES-256 or higher.")

	// 1. Generate Conflict Matrix via SSE
	mode.Store(0)
	req, _ := http.NewRequest(
		http.MethodPost,
		ts.URL+"/api/kbs/"+kbID+"/deliverables/conflict_matrix/generate",
		strings.NewReader(`{}`),
	)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("generate sse failed: status=%v err=%v", resp.StatusCode, err)
	}
	var gotScopeEvent bool
	var deliv db.Deliverable
	scanner := bufio.NewScanner(resp.Body)
	var curEv string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event:") {
			curEv = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if curEv == "scope" {
				gotScopeEvent = true
			} else if curEv == "deliverable" {
				_ = json.Unmarshal([]byte(raw), &deliv)
			}
		}
	}
	resp.Body.Close()

	if !gotScopeEvent {
		t.Fatal("expected scope SSE event during deliverable generation")
	}
	if deliv.Format != "json" {
		t.Fatalf("expected format=json, got %q", deliv.Format)
	}
	if deliv.ScopedDocCount != 2 || deliv.TotalDocCount != 2 {
		t.Fatalf("unexpected doc counts: scoped=%d total=%d", deliv.ScopedDocCount, deliv.TotalDocCount)
	}
	if len(deliv.Citations) != 2 {
		t.Fatalf("expected 2 verified citations, got %d: %+v", len(deliv.Citations), deliv.Citations)
	}
	if deliv.SourceSignature == "" {
		t.Fatal("expected non-empty source_signature")
	}
	if !strings.Contains(deliv.MarkdownText, "## Verified Sources") || !strings.Contains(deliv.MarkdownText, "Target Throughput & QPS") {
		t.Fatalf("expected exportable markdown with provenance footer, got:\n%s", deliv.MarkdownText)
	}

	// 2. List deliverables -> not stale initially
	listDelivs := func(query string) (bool, []db.Deliverable) {
		r, err := client.Get(ts.URL + "/api/kbs/" + kbID + "/deliverables" + query)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("list deliverables failed: %v", err)
		}
		defer r.Body.Close()
		var out struct {
			Data struct {
				Deliverables []db.Deliverable `json:"deliverables"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		if len(out.Data.Deliverables) == 0 {
			return false, nil
		}
		return out.Data.Deliverables[0].IsStale, out.Data.Deliverables
	}

	if stale, _ := listDelivs(""); stale {
		t.Fatal("freshly generated deliverable should not be stale")
	}

	// Re-scoping to doc1 only should immediately mark stale
	if stale, _ := listDelivs("?doc_ids=" + doc1.ID); !stale {
		t.Fatal("expected deliverable to be stale when scope changes to subset")
	}

	// Uploading a 3rd doc should mark full-KB snapshot stale
	_ = uploadTestDoc(t, client, ts.URL, kbID, "DR_Plan.md", "# Disaster Recovery\nTarget RTO < 4 hours.")
	if stale, _ := listDelivs(""); !stale {
		t.Fatal("expected deliverable to be stale after adding new document")
	}

	// 3. Test malformed JSON graceful fallback to Markdown (with [S1] preserved!)
	mode.Store(1)
	resp, err = client.Post(
		ts.URL+"/api/kbs/"+kbID+"/deliverables/key_rules/generate",
		"application/json",
		strings.NewReader(fmt.Sprintf(`{"doc_ids":[%q]}`, doc1.ID)),
	)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("fallback generate failed: status=%v err=%v", resp.StatusCode, err)
	}
	var fbOut struct {
		Data db.Deliverable `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&fbOut)
	resp.Body.Close()
	if fbOut.Data.Format != "markdown" {
		t.Fatalf("expected markdown fallback, got %q", fbOut.Data.Format)
	}
	if len(fbOut.Data.Citations) != 1 || fbOut.Data.Citations[0].DocID != doc1.ID {
		t.Fatalf("expected [S1] citation preserved in markdown fallback, got %+v", fbOut.Data.Citations)
	}

	// 4. Test scoped Ask chat with doc_ids + persisted scope_meta
	mode.Store(2)
	resp, _ = client.Post(
		ts.URL+"/api/conversations",
		"application/json",
		strings.NewReader(fmt.Sprintf(`{"kb_id":%q,"title":"Scoped Ask"}`, kbID)),
	)
	var convResp struct {
		Data db.Conversation `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&convResp)
	resp.Body.Close()

	chatBody := fmt.Sprintf(`{"message":"QPS 基线是多少","kb_id":%q,"doc_ids":[%q]}`, kbID, doc1.ID)
	resp, err = client.Post(ts.URL+"/api/conversations/"+convResp.Data.ID+"/chat", "application/json", strings.NewReader(chatBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("scoped chat failed: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	resp, _ = client.Get(ts.URL + "/api/conversations/" + convResp.Data.ID)
	var histOut struct {
		Data struct {
			Messages []db.Message `json:"messages"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&histOut)
	resp.Body.Close()

	if len(histOut.Data.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(histOut.Data.Messages))
	}
	assistantMsg := histOut.Data.Messages[1]
	if assistantMsg.ScopeMeta == nil || assistantMsg.ScopeMeta.ScopedDocs != 1 || assistantMsg.ScopeMeta.TotalDocs != 3 {
		t.Fatalf("expected persisted scope_meta (1 of 3), got %+v", assistantMsg.ScopeMeta)
	}
	if len(assistantMsg.Citations) != 1 || assistantMsg.Citations[0].DocID != doc1.ID {
		t.Fatalf("expected citation strictly from scoped doc1 (%s), got %+v", doc1.ID, assistantMsg.Citations)
	}
	_ = doc2
}
