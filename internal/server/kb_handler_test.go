package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"payabase/internal/config"
	"payabase/internal/db"
)

func setupTestServer(t *testing.T, accessToken string) (*httptest.Server, string) {
	t.Helper()
	tmpDir := t.TempDir()
	filesDir := filepath.Join(tmpDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        filepath.Join(tmpDir, "test.db"),
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{1}, 32),
		AccessToken:   accessToken,
		CORSOrigins:   []string{"http://localhost:5173"},
		MaxUploadSize: 10 << 20,
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, store, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, filesDir
}

func TestKBDocumentUploadSearchLifecycle(t *testing.T) {
	ts, filesDir := setupTestServer(t, "")
	client := ts.Client()

	// 1. Health check
	resp, err := client.Get(ts.URL + "/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health failed: status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// 2. Create KB
	kbBody := bytes.NewBufferString(`{"name":"研发知识库","description":"个人笔记"}`)
	resp, err = client.Post(ts.URL+"/api/kbs", "application/json", kbBody)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create kb failed: status=%d err=%v", resp.StatusCode, err)
	}
	var createKBResp struct {
		Data db.KnowledgeBase `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&createKBResp); err != nil {
		t.Fatalf("decode kb: %v", err)
	}
	resp.Body.Close()
	kbID := createKBResp.Data.ID
	if kbID == "" {
		t.Fatal("empty kb id")
	}

	// 3. Upload Markdown document
	mdContent := "# 部署指南\n\n## 数据库配置\n使用 SQLite WAL 模式，无需启动 PostgreSQL。\n\n## 内存占用\n单二进制常驻内存约 40MB。\n"
	upload := func() (*http.Response, map[string]any) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		fw, err := w.CreateFormFile("file", "deploy.md")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(mdContent))
		_ = w.Close()

		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/kbs/"+kbID+"/docs", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("upload failed: %v", err)
		}
		defer r.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("decode upload resp: %v", err)
		}
		return r, out
	}

	upResp, upPayload := upload()
	if upResp.StatusCode != http.StatusCreated {
		t.Fatalf("want 201, got %d: %v", upResp.StatusCode, upPayload)
	}
	docMap := upPayload["data"].(map[string]any)
	docID := docMap["id"].(string)
	if int(docMap["section_count"].(float64)) != 2 {
		t.Errorf("want 2 sections, got %v", docMap["section_count"])
	}

	// 4. Duplicate upload returns 200 + duplicate=true
	dupResp, dupPayload := upload()
	if dupResp.StatusCode != http.StatusOK {
		t.Fatalf("duplicate upload want 200, got %d", dupResp.StatusCode)
	}
	if dupPayload["meta"].(map[string]any)["duplicate"] != true {
		t.Errorf("expected duplicate=true, got %v", dupPayload["meta"])
	}

	// 5. Instant Chinese full-text search
	searchBody := bytes.NewBufferString(`{"query":"常驻内存","limit":5}`)
	resp, err = client.Post(ts.URL+"/api/kbs/"+kbID+"/search", "application/json", searchBody)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("search failed: status=%d err=%v", resp.StatusCode, err)
	}
	var searchResp struct {
		Data struct {
			Hits  []db.SearchHit `json:"hits"`
			Total int            `json:"total"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&searchResp); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	resp.Body.Close()
	if searchResp.Data.Total != 1 || searchResp.Data.Hits[0].DocID != docID {
		t.Fatalf("unexpected search hits: %+v", searchResp.Data.Hits)
	}

	// 6. Get document full content + targeted section window
	resp, err = client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docID + "/sections?section_no=2&window=1")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get section window failed: %v", err)
	}
	var secResp struct {
		Data []db.DocSection `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&secResp)
	resp.Body.Close()
	if len(secResp.Data) != 2 {
		t.Errorf("expected 2 sections in window, got %d", len(secResp.Data))
	}

	// 7. Delete document removes disk file & clears FTS search
	storedFile := filepath.Join(filesDir, kbID, docID+".md")
	if _, err := os.Stat(storedFile); err != nil {
		t.Fatalf("expected stored file at %s: %v", storedFile, err)
	}
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/kbs/"+kbID+"/docs/"+docID, nil)
	resp, err = client.Do(delReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("delete doc failed: %v", err)
	}
	resp.Body.Close()
	if _, err := os.Stat(storedFile); !os.IsNotExist(err) {
		t.Errorf("expected stored file removed after doc delete")
	}
}

func TestAccessTokenMiddleware(t *testing.T) {
	ts, _ := setupTestServer(t, "secret-token-123")
	client := ts.Client()

	// /health stays accessible without auth
	resp, err := client.Get(ts.URL + "/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health should bypass auth, got %v", resp.StatusCode)
	}
	resp.Body.Close()

	// /api/kbs without token -> 401
	resp, err = client.Get(ts.URL + "/api/kbs")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %v", resp.StatusCode)
	}
	resp.Body.Close()

	// /api/kbs with valid Bearer token -> 200
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/kbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token-123")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %v", resp.StatusCode)
	}
	resp.Body.Close()
}
