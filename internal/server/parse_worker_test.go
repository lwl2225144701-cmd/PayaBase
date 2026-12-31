package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"time"

	"payabase/internal/config"
	"payabase/internal/db"
	"payabase/internal/parser"
)

func buildValidTestPDF(text string) []byte {
	stream := ""
	if text != "" {
		stream = fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	}
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(stream), stream),
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = buf.Len()
		buf.WriteString(o)
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefPos)
	return buf.Bytes()
}

func uploadBytesToKB(
	t *testing.T,
	client *http.Client,
	baseURL, kbID, filename string,
	raw []byte,
) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	resp, err := client.Post(baseURL+"/api/kbs/"+kbID+"/docs", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatalf("POST upload %s: %v", filename, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func createKBForWorkerTest(t *testing.T, client *http.Client, baseURL, name string) string {
	t.Helper()
	resp, err := client.Post(baseURL+"/api/kbs", "application/json", bytes.NewBufferString(`{"name":"`+name+`"}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create kb failed: err=%v status=%v", err, resp)
	}
	defer resp.Body.Close()
	var out struct {
		Data db.KnowledgeBase `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Data.ID
}

func TestAsyncPDFUploadLifecycleAndFTS5Search(t *testing.T) {
	ts, _ := setupTestServer(t, "")
	client := ts.Client()
	kbID := createKBForWorkerTest(t, client, ts.URL, "异步解析库")

	// 1. Valid PDF upload immediately returns 202 Accepted (pending), then finishes ready & FTS5-searchable.
	pdfBytes := buildValidTestPDF("PayaBase async worker pipeline verification token AlphaBeta2026.")
	code, payload := uploadBytesToKB(t, client, ts.URL, kbID, "async-demo.pdf", pdfBytes)
	if code != http.StatusAccepted {
		t.Fatalf("expected HTTP 202 for PDF upload, got %d: %v", code, payload)
	}
	docMap := payload["data"].(map[string]any)
	docID := docMap["id"].(string)
	if docMap["parse_status"] != db.ParseStatusPending {
		t.Errorf("expected initial parse_status=pending, got %v", docMap["parse_status"])
	}

	doc := waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)
	if doc.ParseStatus != db.ParseStatusReady {
		t.Fatalf("expected parse_status=ready, got %q (err=%q)", doc.ParseStatus, doc.ParseError)
	}
	if doc.ParseEngine != parser.PDFModeBuiltin || doc.ParseProgress != "" || doc.ParseError != "" {
		t.Errorf("unexpected ready metadata: engine=%q progress=%q err=%q", doc.ParseEngine, doc.ParseProgress, doc.ParseError)
	}

	hits := searchKBForTest(t, client, ts.URL, kbID, "AlphaBeta2026", docID)
	if len(hits) == 0 {
		t.Fatalf("expected FTS5 search hit after async PDF became ready, got 0")
	}

	// 2. Re-uploading identical ready PDF still triggers SHA-256 dedup (HTTP 200).
	dupCode, dupPayload := uploadBytesToKB(t, client, ts.URL, kbID, "async-demo.pdf", pdfBytes)
	if dupCode != http.StatusOK || dupPayload["meta"].(map[string]any)["duplicate"] != true {
		t.Fatalf("expected HTTP 200 duplicate=true for ready PDF, got %d %v", dupCode, dupPayload)
	}

	// 3. POST /reparse on PDF returns 202 Accepted and completes back to ready.
	repResp, err := client.Post(ts.URL+"/api/kbs/"+kbID+"/docs/"+docID+"/reparse", "application/json", nil)
	if err != nil || repResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected HTTP 202 for PDF reparse, got err=%v status=%v", err, repResp)
	}
	repResp.Body.Close()
	doc = waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)
	if doc.ParseStatus != db.ParseStatusReady {
		t.Fatalf("expected reparsed PDF to return to ready, got %q", doc.ParseStatus)
	}
}

func TestAsyncCorruptPDFMarksFailedAndAllowsReuploadRetry(t *testing.T) {
	ts, _ := setupTestServer(t, "")
	client := ts.Client()
	kbID := createKBForWorkerTest(t, client, ts.URL, "异常重试库")

	corrupt := []byte("NOT A REAL PDF FILE CONTENT")
	code, payload := uploadBytesToKB(t, client, ts.URL, kbID, "broken.pdf", corrupt)
	if code != http.StatusAccepted {
		t.Fatalf("expected HTTP 202 for corrupt PDF upload, got %d: %v", code, payload)
	}
	docID := payload["data"].(map[string]any)["id"].(string)

	doc := waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)
	if doc.ParseStatus != db.ParseStatusFailed {
		t.Fatalf("expected parse_status=failed for corrupt PDF, got %q", doc.ParseStatus)
	}
	if !strings.Contains(doc.ParseError, "文档解析失败") {
		t.Errorf("expected friendly Chinese parse_error, got %q", doc.ParseError)
	}

	// Re-uploading the exact same failed PDF must re-enqueue (202, retried=true) instead of deadlocking in dedup.
	retryCode, retryPayload := uploadBytesToKB(t, client, ts.URL, kbID, "broken.pdf", corrupt)
	if retryCode != http.StatusAccepted {
		t.Fatalf("expected HTTP 202 on re-upload of failed PDF, got %d %v", retryCode, retryPayload)
	}
	meta := retryPayload["meta"].(map[string]any)
	if meta["retried"] != true {
		t.Errorf("expected meta.retried=true, got %v", meta)
	}
	if retryPayload["data"].(map[string]any)["id"].(string) != docID {
		t.Errorf("expected retry to reuse existing doc ID %s", docID)
	}
	// Let the retry settle cleanly before cleanup.
	_ = waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)
}

func TestAsyncParseDeleteRaceLeavesZeroOrphanFiles(t *testing.T) {
	tmpDir := t.TempDir()
	filesDir := filepath.Join(tmpDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(tmpDir, "race.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	startedCh := make(chan struct{}, 1)
	releaseCh := make(chan struct{})

	// Controlled parser that pauses mid-flight and emits an image asset on resume.
	fakeParse := func(filename string, data []byte, opts parser.ParseOptions) (*parser.ParsedDocument, error) {
		if opts.OnProgress != nil {
			opts.OnProgress(1, 3, "正在视觉解析第 1/3 页")
		}
		select {
		case startedCh <- struct{}{}:
		default:
		}
		// Wait until test triggers delete (or context cancels).
		select {
		case <-releaseCh:
		case <-opts.Context.Done():
			return nil, opts.Context.Err()
		}
		return &parser.ParsedDocument{
			FileType:   "pdf",
			ContentMD:  "# Orphan Check\n\nShould never be committed after delete.",
			CharCount:  50,
			EngineUsed: "vlm",
			Outline:    []db.OutlineItem{{SectionNo: 1, Heading: "Orphan Check", Level: 1, StartLine: 1, EndLine: 3, CharCount: 50}},
			Sections:   []db.DocSection{{SectionNo: 1, Heading: "Orphan Check", Level: 1, StartLine: 1, EndLine: 3, Content: "Should never be committed", CharCount: 50}},
			Assets:     []parser.ExtractedAsset{{Filename: "img_01.png", MIMEType: "image/png", Data: []byte("PNGDATA")}},
		}, nil
	}

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        filepath.Join(tmpDir, "race.db"),
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{2}, 32),
		CORSOrigins:   []string{"http://localhost:5173"},
		MaxUploadSize: 32 << 20,
	}
	srv := New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)), WithParseFunc(fakeParse))
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	client := ts.Client()
	kbID := createKBForWorkerTest(t, client, ts.URL, "删除竞态库")

	code, payload := uploadBytesToKB(t, client, ts.URL, kbID, "slow.pdf", buildValidTestPDF("slow"))
	if code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", code)
	}
	docID := payload["data"].(map[string]any)["id"].(string)

	// Wait until worker is actively parsing inside fakeParse.
	select {
	case <-startedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start parsing in time")
	}

	// Verify progress was persisted while running.
	midDoc := getDocForTest(t, client, ts.URL, kbID, docID)
	if midDoc.ParseStatus != db.ParseStatusParsing || !strings.Contains(midDoc.ParseProgress, "1/3") {
		t.Errorf("expected parsing progress '1/3', got status=%q progress=%q", midDoc.ParseStatus, midDoc.ParseProgress)
	}

	// Delete document mid-parse.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/kbs/"+kbID+"/docs/"+docID, nil)
	delResp, err := client.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE mid-parse failed: err=%v status=%v", err, delResp)
	}
	delResp.Body.Close()

	close(releaseCh)
	// Allow worker goroutine to wind down cleanly.
	srv.Close()

	// Assert zero leftover raw files, _assets, or _assets_tmp_* directories.
	entries, _ := os.ReadDir(filepath.Join(filesDir, kbID))
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected zero orphan files in KB files dir after mid-parse delete, found: %v", names)
	}
	if hits, _ := store.SearchSections(context.Background(), kbID, "", "Orphan", 10); len(hits) != 0 {
		t.Errorf("expected 0 FTS5 hits after mid-parse delete, got %d", len(hits))
	}
}

func TestParseWorkerRecoversPendingOnServerRestartAndHandlesPanic(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "restart.db")
	filesDir := filepath.Join(tmpDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Seed a pending PDF directly into SQLite + disk (simulating a server crash before parsing finished).
	store1, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kb := &db.KnowledgeBase{ID: "kb-recover", Name: "恢复测试库"}
	if err := store1.CreateKB(ctx, kb); err != nil {
		t.Fatal(err)
	}
	pdfBytes := buildValidTestPDF("RecoveredAfterRestartMarker9981.")
	kbDir := filepath.Join(filesDir, kb.ID)
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	storedPath := filepath.Join(kbDir, "doc-pending.pdf")
	if err := os.WriteFile(storedPath, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pdfBytes)
	pendingDoc := &db.Document{
		ID:            "doc-pending",
		KBID:          kb.ID,
		Title:         "recover-me.pdf",
		FileType:      "pdf",
		FileSize:      int64(len(pdfBytes)),
		FilePath:      storedPath,
		ContentHash:   hex.EncodeToString(sum[:]),
		ParseStatus:   db.ParseStatusPending,
		ParseProgress: "排队中",
	}
	if err := store1.CreatePendingDocument(ctx, pendingDoc); err != nil {
		t.Fatal(err)
	}
	_ = store1.Close()

	// 2. Reopen DB and start a fresh Server -> RecoverIncomplete() must auto-parse doc-pending to ready.
	store2, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store2.Close() })

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        dbPath,
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{3}, 32),
		CORSOrigins:   []string{"http://localhost:5173"},
		MaxUploadSize: 32 << 20,
	}
	srv := New(cfg, store2, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	recovered := waitForDocTerminal(t, ts.Client(), ts.URL, kb.ID, "doc-pending", 10*time.Second)
	if recovered.ParseStatus != db.ParseStatusReady {
		t.Fatalf("expected recovered pending doc to become ready, got %q (err=%q)", recovered.ParseStatus, recovered.ParseError)
	}
	if hits := searchKBForTest(t, ts.Client(), ts.URL, kb.ID, "RecoveredAfterRestartMarker9981", "doc-pending"); len(hits) == 0 {
		t.Fatalf("expected FTS5 hit on recovered document")
	}

	// 3. Panic safety check: panicking parser must not crash the process and must mark doc as failed.
	panicSrv := New(cfg, store2, slog.New(slog.NewTextHandler(io.Discard, nil)), WithParseFunc(func(filename string, data []byte, opts parser.ParseOptions) (*parser.ParsedDocument, error) {
		panic("simulated parser crash")
	}))
	t.Cleanup(panicSrv.Close)
	panicTS := httptest.NewServer(panicSrv.Handler())
	t.Cleanup(panicTS.Close)

	code, payload := uploadBytesToKB(t, panicTS.Client(), panicTS.URL, kb.ID, "panic.pdf", buildValidTestPDF("panic payload"))
	if code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", code)
	}
	panicDocID := payload["data"].(map[string]any)["id"].(string)
	failedDoc := waitForDocTerminal(t, panicTS.Client(), panicTS.URL, kb.ID, panicDocID, 10*time.Second)
	if failedDoc.ParseStatus != db.ParseStatusFailed || !strings.Contains(failedDoc.ParseError, "异常") {
		t.Fatalf("expected panic to mark doc failed with friendly message, got status=%q err=%q", failedDoc.ParseStatus, failedDoc.ParseError)
	}
}

func TestParseWorkerMultiPhaseProgressTransitions(t *testing.T) {
	// Unit-check phase classification across all pipeline stages.
	cases := map[string]string{
		"正在读取文件":       "read",
		"正在解析第 4/15 页":  "parse_pages",
		"正在理解第 1/7 张图示": "caption_images",
		"正在视觉解析第 2/8 页": "vlm_pages",
		"正在写入索引":       "index",
	}
	for stage, want := range cases {
		if got := progressStagePhase(stage); got != want {
			t.Errorf("progressStagePhase(%q) = %q, want %q", stage, got, want)
		}
	}

	tmpDir := t.TempDir()
	filesDir := filepath.Join(tmpDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(tmpDir, "phase.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	captionPhaseReached := make(chan struct{}, 1)
	releaseCh := make(chan struct{})

	fakeParse := func(filename string, data []byte, opts parser.ParseOptions) (*parser.ParsedDocument, error) {
		if opts.OnProgress != nil {
			// Phase 1 reaches done=5/5, then transitions to Phase 2 with done=1/3 (smaller done!).
			opts.OnProgress(1, 5, "正在解析第 1/5 页")
			opts.OnProgress(5, 5, "正在解析第 5/5 页")
			opts.OnProgress(1, 3, "正在理解第 1/3 张图示")
			// Out-of-order regression within the same phase must still be dropped.
			opts.OnProgress(0, 3, "正在理解第 0/3 张图示")
		}
		select {
		case captionPhaseReached <- struct{}{}:
		default:
		}
		select {
		case <-releaseCh:
		case <-opts.Context.Done():
			return nil, opts.Context.Err()
		}
		if opts.OnProgress != nil {
			opts.OnProgress(3, 3, "正在理解第 3/3 张图示")
		}
		return &parser.ParsedDocument{
			FileType:   "pdf",
			ContentMD:  "# Multi Phase\n\nAll phases completed.",
			CharCount:  30,
			EngineUsed: parser.PDFModeBuiltin,
			Outline:    []db.OutlineItem{{SectionNo: 1, Heading: "Multi Phase", Level: 1, StartLine: 1, EndLine: 3, CharCount: 30}},
			Sections:   []db.DocSection{{SectionNo: 1, Heading: "Multi Phase", Level: 1, StartLine: 1, EndLine: 3, Content: "All phases completed.", CharCount: 30}},
		}, nil
	}

	cfg := &config.Config{
		Addr:          "127.0.0.1:0",
		DataDir:       tmpDir,
		DBPath:        filepath.Join(tmpDir, "phase.db"),
		FilesDir:      filesDir,
		SecretKey:     bytes.Repeat([]byte{4}, 32),
		CORSOrigins:   []string{"http://localhost:5173"},
		MaxUploadSize: 32 << 20,
	}
	srv := New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)), WithParseFunc(fakeParse))
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	client := ts.Client()
	kbID := createKBForWorkerTest(t, client, ts.URL, "多阶段进度库")
	code, payload := uploadBytesToKB(t, client, ts.URL, kbID, "multiphase.pdf", buildValidTestPDF("phase"))
	if code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", code)
	}
	docID := payload["data"].(map[string]any)["id"].(string)

	select {
	case <-captionPhaseReached:
	case <-time.After(5 * time.Second):
		t.Fatal("caption phase not reached in time")
	}

	midDoc := getDocForTest(t, client, ts.URL, kbID, docID)
	if midDoc.ParseProgress != "正在理解第 1/3 张图示" {
		t.Fatalf("expected phase transition progress '正在理解第 1/3 张图示' (not swallowed by maxDone=5), got %q", midDoc.ParseProgress)
	}

	close(releaseCh)
	finalDoc := waitForDocTerminal(t, client, ts.URL, kbID, docID, 10*time.Second)
	if finalDoc.ParseStatus != db.ParseStatusReady || finalDoc.ParseProgress != "" {
		t.Fatalf("expected ready with empty progress, got status=%q progress=%q", finalDoc.ParseStatus, finalDoc.ParseProgress)
	}
}
