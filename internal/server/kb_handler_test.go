package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		MaxUploadSize: 32 << 20,
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, store, logger)
	t.Cleanup(srv.Close)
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

func TestDocxAssetServeAndCleanup(t *testing.T) {
	ts, filesDir := setupTestServer(t, "")
	client := ts.Client()

	// Create KB
	resp, err := client.Post(ts.URL+"/api/kbs", "application/json", bytes.NewBufferString(`{"name":"图文测试"}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create kb failed: %v", err)
	}
	var kbResp struct {
		Data db.KnowledgeBase `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&kbResp)
	resp.Body.Close()
	kbID := kbResp.Data.ID

	// Build minimal DOCX with 1 embedded PNG
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00}
	files := map[string][]byte{
		"word/_rels/document.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="media/image1.png"/></Relationships>`),
		"word/document.xml":            []byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"><w:body><w:p><w:r><w:t>插图测试</w:t></w:r><w:r><w:drawing><wp:docPr descr="示例图"/><a:blip r:embed="rId1"/></w:drawing></w:r></w:p></w:body></w:document>`),
		"word/media/image1.png":        pngBytes,
	}
	for name, content := range files {
		w, _ := zw.Create(name)
		_, _ = w.Write(content)
	}
	_ = zw.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "sample.docx")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	resp, err = client.Post(ts.URL+"/api/kbs/"+kbID+"/docs", mw.FormDataContentType(), &body)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload docx failed: status=%d err=%v", resp.StatusCode, err)
	}
	var upResp struct {
		Data db.Document    `json:"data"`
		Meta map[string]any `json:"meta"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&upResp)
	resp.Body.Close()
	docID := upResp.Data.ID

	if upResp.Meta["asset_count"] != float64(1) {
		t.Fatalf("expected asset_count=1, got %v", upResp.Meta)
	}

	// Verify asset endpoint serves exact PNG bytes with safe CSP header
	assetURL := ts.URL + "/api/kbs/" + kbID + "/docs/" + docID + "/assets/img_01.png"
	resp, err = client.Get(assetURL)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get asset failed: status=%d err=%v", resp.StatusCode, err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(gotBytes, pngBytes) || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected asset response: ct=%q len=%d", resp.Header.Get("Content-Type"), len(gotBytes))
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("expected Content-Security-Policy header on asset response")
	}

	// Verify SVG assets always enforce sandbox CSP to mitigate stored XSS
	svgPath := filepath.Join(filesDir, kbID, docID+"_assets", "evil.svg")
	_ = os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 0o644)
	resp, err = client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docID + "/assets/evil.svg")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get svg asset failed: status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("expected sandbox CSP for SVG asset, got %q", csp)
	}

	// Verify document content_md references the asset URL cleanly
	resp, _ = client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docID)
	var docResp struct {
		Data db.Document `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&docResp)
	resp.Body.Close()
	if !strings.Contains(docResp.Data.ContentMD, "/api/kbs/"+kbID+"/docs/"+docID+"/assets/img_01.png") {
		t.Fatalf("expected asset link in content_md, got:\n%s", docResp.Data.ContentMD)
	}

	// Delete doc cleans up _assets directory
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/kbs/"+kbID+"/docs/"+docID, nil)
	resp, _ = client.Do(delReq)
	resp.Body.Close()
	if _, err := os.Stat(filepath.Join(filesDir, kbID, docID+"_assets")); !os.IsNotExist(err) {
		t.Errorf("expected _assets dir removed on doc delete")
	}
}

func TestAdaptivePDFSettingsAndVisionDiscovery(t *testing.T) {
	// 1. Vision model heuristic accuracy (never misclassifies text-only models).
	if !isLikelyVisionModel("gpt-4o-mini") || !isLikelyVisionModel("Qwen/Qwen2.5-VL-72B-Instruct") || !isLikelyVisionModel("gemini-2.5-flash") || !isLikelyVisionModel("qwen2.5vl:7b") || !isLikelyVisionModel("deepseek-v4.1-flash") {
		t.Fatalf("expected known vision models to be detected")
	}
	if isLikelyVisionModel("deepseek-chat") || isLikelyVisionModel("deepseek-reasoner") || isLikelyVisionModel("qwen2.5:7b") || isLikelyVisionModel("text-embedding-3-large") {
		t.Fatalf("text-only models must not be classified as vision models")
	}

	// 2. Default PDF settings start in adaptive "auto" mode and auto-discover a newly saved vision model.
	ts, _ := setupTestServer(t, "")
	client := ts.Client()

	resp, err := client.Get(ts.URL + "/api/settings/pdf-parser")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET pdf-parser settings failed: err=%v", err)
	}
	var before struct {
		Data PDFParserConfigView `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&before)
	resp.Body.Close()
	if before.Data.Mode != "auto" || before.Data.FallbackEngine != "auto" {
		t.Fatalf("expected default mode=auto fallback=auto, got %+v", before.Data)
	}

	// Add a default model -> silent auto strategy should automatically associate it for scanned PDF fallback.
	modelBody := bytes.NewBufferString(`{"label":"OpenGo","provider":"openai_compatible","base_url":"https://api.openai.com/v1","api_key":"sk-test","model_name":"deepseek-v4.1-flash","is_default":true}`)
	resp, err = client.Post(ts.URL+"/api/models", "application/json", modelBody)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create default model failed: status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	resp, err = client.Get(ts.URL + "/api/settings/pdf-parser")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET pdf-parser settings after model save failed: err=%v", err)
	}
	var after struct {
		Data PDFParserConfigView `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&after)
	resp.Body.Close()
	if after.Data.PDFRenderer != "none" && (!after.Data.AutoFallbackReady || !strings.Contains(after.Data.AutoFallbackSummary, "deepseek-v4.1-flash")) {
		t.Fatalf("expected adaptive settings to auto-discover default model deepseek-v4.1-flash, got %+v", after.Data)
	}
}

func TestGetDocRawInlinePDFPreviewAndMissing404(t *testing.T) {
	ts, filesDir := setupTestServer(t, "")
	client := ts.Client()
	kbID := createKBForWorkerTest(t, client, ts.URL, "原件预览库")

	pdfBytes := buildValidTestPDF("Raw inline preview test content.")
	code, payload := uploadBytesToKB(t, client, ts.URL, kbID, "preview-me.pdf", pdfBytes)
	if code != http.StatusAccepted {
		t.Fatalf("expected HTTP 202 for PDF upload, got %d %v", code, payload)
	}
	docID := payload["data"].(map[string]any)["id"].(string)

	// GET /raw should serve original PDF inline with application/pdf & security/cache headers.
	resp, err := client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docID + "/raw")
	if err != nil {
		t.Fatalf("GET /raw failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 from /raw, got %d: %s", resp.StatusCode, string(body))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("expected Content-Type application/pdf, got %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "inline" {
		t.Errorf("expected Content-Disposition inline, got %q", cd)
	}
	if nosniff := resp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("expected X-Content-Type-Options nosniff, got %q", nosniff)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "private, max-age=3600" {
		t.Errorf("expected Cache-Control private, max-age=3600, got %q", cc)
	}
	if !bytes.Equal(body, pdfBytes) {
		t.Errorf("raw PDF response bytes mismatch: got %d bytes, want %d", len(body), len(pdfBytes))
	}

	// Wait for background worker to settle before removing raw file to test 404.
	_ = waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)

	// Missing raw file on disk returns clean Chinese 404.
	_ = os.Remove(filepath.Join(filesDir, kbID, docID+".pdf"))
	missingResp, err := client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docID + "/raw")
	if err != nil {
		t.Fatalf("GET missing /raw failed: %v", err)
	}
	missingBody, _ := io.ReadAll(missingResp.Body)
	missingResp.Body.Close()
	if missingResp.StatusCode != http.StatusNotFound || !strings.Contains(string(missingBody), "未找到原始文档文件") {
		t.Errorf("expected Chinese 404 for missing raw file, got HTTP %d: %s", missingResp.StatusCode, string(missingBody))
	}
}
