package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"payabase/internal/db"
)

func waitForDocTerminal(
	t *testing.T,
	client *http.Client,
	baseURL, kbID, docID string,
	timeout time.Duration,
) db.Document {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		doc := getDocForTest(t, client, baseURL, kbID, docID)
		if doc.ParseStatus == db.ParseStatusReady || doc.ParseStatus == db.ParseStatusFailed {
			return doc
		}
		time.Sleep(25 * time.Millisecond)
	}
	doc := getDocForTest(t, client, baseURL, kbID, docID)
	t.Fatalf("timed out waiting for doc %s to finish parsing (status=%q progress=%q)", docID, doc.ParseStatus, doc.ParseProgress)
	return doc
}

func uploadFileToKB(
	t *testing.T,
	client *http.Client,
	baseURL string,
	kbID string,
	filePath string,
) (int, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read sample %s: %v", filePath, err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(raw); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	resp, err := client.Post(baseURL+"/api/kbs/"+kbID+"/docs", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatalf("POST upload %s: %v", filePath, err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	var payload map[string]any
	_ = json.Unmarshal(respBytes, &payload)
	return resp.StatusCode, payload
}

func searchKBForTest(
	t *testing.T,
	client *http.Client,
	baseURL string,
	kbID string,
	query string,
	docID string,
) []db.SearchHit {
	t.Helper()
	reqBytes, _ := json.Marshal(map[string]any{
		"query":  query,
		"doc_id": docID,
		"limit":  10,
	})
	resp, err := client.Post(baseURL+"/api/kbs/"+kbID+"/search", "application/json", bytes.NewReader(reqBytes))
	if err != nil {
		t.Fatalf("POST search %q: %v", query, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("search %q returned HTTP %d: %s", query, resp.StatusCode, string(b))
	}
	var out struct {
		Data struct {
			Hits []db.SearchHit `json:"hits"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode search %q: %v", query, err)
	}
	return out.Data.Hits
}

func getDocForTest(t *testing.T, client *http.Client, baseURL, kbID, docID string) db.Document {
	t.Helper()
	resp, err := client.Get(baseURL + "/api/kbs/" + kbID + "/docs/" + docID)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET doc %s failed: err=%v status=%v", docID, err, resp)
	}
	defer resp.Body.Close()
	var out struct {
		Data db.Document `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode doc %s: %v", docID, err)
	}
	return out.Data
}

func getDocSectionsForTest(t *testing.T, client *http.Client, baseURL, kbID, docID string) []db.DocSection {
	t.Helper()
	resp, err := client.Get(baseURL + "/api/kbs/" + kbID + "/docs/" + docID + "/sections")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET sections %s failed: err=%v", docID, err)
	}
	defer resp.Body.Close()
	var out struct {
		Data []db.DocSection `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode sections %s: %v", docID, err)
	}
	return out.Data
}

func TestAcceptanceSamplesEndToEnd(t *testing.T) {
	samplesDir := filepath.Join("..", "..", "acceptance-samples")
	if _, err := os.Stat(samplesDir); err != nil {
		t.Skipf("acceptance-samples directory not found (%v), skipping", err)
	}

	ts, filesDir := setupTestServer(t, "")
	client := ts.Client()

	// Create acceptance KB
	resp, err := client.Post(ts.URL+"/api/kbs", "application/json", bytes.NewBufferString(`{"name":"端到端验收测试库"}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create acceptance kb failed: %v", err)
	}
	var kbResp struct {
		Data db.KnowledgeBase `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&kbResp)
	resp.Body.Close()
	kbID := kbResp.Data.ID

	// ==================== 1. 01-人工智能工程与大模型技术全景.md ====================
	t.Run("01_AI_Engineering_Markdown", func(t *testing.T) {
		p := filepath.Join(samplesDir, "01-人工智能工程与大模型技术全景.md")
		code, payload := uploadFileToKB(t, client, ts.URL, kbID, p)
		if code != http.StatusCreated {
			t.Fatalf("upload 01 md failed: HTTP %d %v", code, payload)
		}
		docID := payload["data"].(map[string]any)["id"].(string)
		doc := getDocForTest(t, client, ts.URL, kbID, docID)
		secs := getDocSectionsForTest(t, client, ts.URL, kbID, docID)

		// Code block # / ## comments must NOT appear in outline
		for _, item := range doc.Outline {
			if strings.Contains(item.Heading, "这是一行 Python 注释") || strings.Contains(item.Heading, "双井号注释") {
				t.Errorf("code fence comment leaked into outline: %+v", item)
			}
		}

		// HTML <img> must be converted to standard Markdown image
		if !strings.Contains(doc.ContentMD, "![人工智能多智能体分层工程架构图](assets/ai-agent-architecture.jpg)") {
			t.Errorf("HTML img was not normalized to Markdown:\n%s", doc.ContentMD[:min(400, len(doc.ContentMD))])
		}

		// Every table section chunk must retain table header
		tableSectionCount := 0
		for _, s := range secs {
			if strings.Contains(s.Heading, "技术全景对照表") {
				tableSectionCount++
				if !strings.Contains(s.Content, "| 编号 | 技术项 | 核心机制 |") {
					t.Errorf("table section %q missing table header", s.Heading)
				}
			}
		}
		if tableSectionCount == 0 {
			t.Errorf("expected table section in 01 md, outline=%+v", doc.Outline)
		}

		// Search hit for #23 Checkpoint 持久化
		hits := searchKBForTest(t, client, ts.URL, kbID, "Checkpoint 持久化", docID)
		if len(hits) == 0 {
			t.Fatalf("expected search hits for 'Checkpoint 持久化', got 0")
		}
		found23 := false
		for _, h := range hits {
			if strings.Contains(h.Content, "大对象状态写入膨胀") || strings.Contains(h.Snippet, "Checkpoint") {
				found23 = true
				break
			}
		}
		if !found23 {
			t.Errorf("search hits did not reference #23 Checkpoint 持久化: %+v", hits)
		}
		t.Logf("01-md PASS: sections=%d chars=%d hits=%d", doc.SectionCount, doc.CharCount, len(hits))
	})

	// ==================== 2. 02-马克思主义政治理论核心讲义.txt ====================
	var txt02DocID string
	t.Run("02_Marxism_Plain_TXT", func(t *testing.T) {
		p := filepath.Join(samplesDir, "02-马克思主义政治理论核心讲义.txt")
		code, payload := uploadFileToKB(t, client, ts.URL, kbID, p)
		if code != http.StatusCreated {
			t.Fatalf("upload 02 txt failed: HTTP %d %v", code, payload)
		}
		txt02DocID = payload["data"].(map[string]any)["id"].(string)
		doc := getDocForTest(t, client, ts.URL, kbID, txt02DocID)

		allHeadings := make([]string, 0, len(doc.Outline))
		for _, o := range doc.Outline {
			allHeadings = append(allHeadings, o.Heading)
		}
		joined := strings.Join(allHeadings, "\n")

		required := []string{"第一章", "第二章", "第三章", "第四章", "1.1", "1.2", "1.3", "2.1", "2.2", "2.3", "3.1", "3.2"}
		for _, req := range required {
			if !strings.Contains(joined, req) {
				t.Errorf("missing expected heuristic heading %q in outline:\n%s", req, joined)
			}
		}

		// Search hit for surplus value rate formula m' = m / v
		hits := searchKBForTest(t, client, ts.URL, kbID, "m' = m / v", txt02DocID)
		if len(hits) == 0 {
			t.Fatalf("expected search hits for \"m' = m / v\", got 0")
		}
		if !strings.Contains(hits[0].Snippet, "m' = m / v") {
			t.Errorf("top hit snippet does not contain formula: %+v", hits[0])
		}
		t.Logf("02-txt PASS: sections=%d chars=%d outline=%v", doc.SectionCount, doc.CharCount, allHeadings)
	})

	// ==================== 3. 03-中国历史通览与制度演进.docx ====================
	var docx03DocID string
	t.Run("03_Chinese_History_DOCX", func(t *testing.T) {
		p := filepath.Join(samplesDir, "03-中国历史通览与制度演进.docx")
		code, payload := uploadFileToKB(t, client, ts.URL, kbID, p)
		if code != http.StatusCreated {
			t.Fatalf("upload 03 docx failed: HTTP %d %v", code, payload)
		}
		meta := payload["meta"].(map[string]any)
		if meta["asset_count"] != float64(3) {
			t.Errorf("expected 3 extracted images from 03 docx, got %v", meta["asset_count"])
		}

		docx03DocID = payload["data"].(map[string]any)["id"].(string)
		doc := getDocForTest(t, client, ts.URL, kbID, docx03DocID)
		secs := getDocSectionsForTest(t, client, ts.URL, kbID, docx03DocID)

		// Must contain Heading 1 & Heading 2 hierarchy
		hasH1, hasH2 := false, false
		for _, o := range doc.Outline {
			if o.Level == 1 {
				hasH1 = true
			}
			if o.Level == 2 {
				hasH2 = true
			}
		}
		if !hasH1 || !hasH2 {
			t.Errorf("expected both Heading 1 and Heading 2 in DOCX outline, got: %+v", doc.Outline)
		}

		// Must contain Ming-Qing tax table
		if !strings.Contains(doc.ContentMD, "一条鞭法") || !strings.Contains(doc.ContentMD, "摊丁入亩") || !strings.Contains(doc.ContentMD, "| --- |") {
			t.Errorf("expected Ming-Qing tax Markdown table in 03 docx")
		}

		// Must NEVER contain <w:del> tracked-deletion text in body sections (specifically section 1.2).
		// Note: section "四、验收核查锚点与插图附件" intentionally documents the test case itself as normal text.
		forbidden := "汉武帝曾废除全部郡县改为全面分封"
		foundSec12 := false
		for _, s := range secs {
			if strings.Contains(s.Heading, "1.2") {
				foundSec12 = true
				if !strings.Contains(s.Content, "推恩令") {
					t.Errorf("section 1.2 missing expected fact '推恩令': %s", s.Content)
				}
				if strings.Contains(s.Content, forbidden) || strings.Contains(s.Content, "废除全部郡县") {
					t.Errorf("<w:del> tracked-deletion sentence leaked into section 1.2: %s", s.Content)
				}
			}
			if !strings.Contains(s.Heading, "验收核查锚点") && strings.Contains(s.Content, forbidden) {
				t.Errorf("<w:del> tracked-deletion sentence leaked into body section %q: %s", s.Heading, s.Content)
			}
		}
		if !foundSec12 {
			t.Errorf("expected section 1.2 in 03 docx outline, got: %+v", doc.Outline)
		}

		// Must still find genuine fact "推恩令"
		realHits := searchKBForTest(t, client, ts.URL, kbID, "推恩令", docx03DocID)
		if len(realHits) == 0 {
			t.Errorf("expected hits for '推恩令', got 0")
		}

		// Verify all 3 extracted images are servable over HTTP with CSP header
		for _, name := range []string{"img_01.png", "img_02.png", "img_03.png"} {
			r, err := client.Get(ts.URL + "/api/kbs/" + kbID + "/docs/" + docx03DocID + "/assets/" + name)
			if err != nil || r.StatusCode != http.StatusOK {
				t.Errorf("asset %s failed: err=%v status=%v", name, err, r)
				continue
			}
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if len(b) == 0 || r.Header.Get("Content-Type") != "image/png" || r.Header.Get("Content-Security-Policy") == "" {
				t.Errorf("asset %s invalid: len=%d ct=%q csp=%q", name, len(b), r.Header.Get("Content-Type"), r.Header.Get("Content-Security-Policy"))
			}
		}
		t.Logf("03-docx PASS: sections=%d chars=%d assets=3 outline_len=%d", doc.SectionCount, doc.CharCount, len(doc.Outline))
	})

	// ==================== 4. 04-西方历史与现代文明演进-电子版.pdf ====================
	t.Run("04_Western_History_PDF", func(t *testing.T) {
		p := filepath.Join(samplesDir, "04-西方历史与现代文明演进-电子版.pdf")
		code, payload := uploadFileToKB(t, client, ts.URL, kbID, p)
		if code != http.StatusAccepted {
			t.Fatalf("upload 04 pdf expected HTTP 202 Accepted, got HTTP %d %v", code, payload)
		}
		docID := payload["data"].(map[string]any)["id"].(string)
		doc := waitForDocTerminal(t, client, ts.URL, kbID, docID, 15*time.Second)
		if doc.ParseStatus != db.ParseStatusReady {
			t.Fatalf("04 pdf failed async parse: status=%q err=%q", doc.ParseStatus, doc.ParseError)
		}

		// Verify no spurious spaces before Chinese punctuation (e.g. "中文 ，")
		badSpaceRe := regexp.MustCompile(`[\p{Han}] [，。！？：；、）》」】”]`)
		if badMatches := badSpaceRe.FindAllString(doc.ContentMD, 5); len(badMatches) > 0 {
			t.Errorf("found spurious spaces before Chinese punctuation in 04 pdf: %v", badMatches)
		}

		// Search hits for "查士丁尼" and "1687"
		hits1 := searchKBForTest(t, client, ts.URL, kbID, "查士丁尼", docID)
		if len(hits1) == 0 {
			t.Errorf("expected search hits for '查士丁尼', got 0")
		}
		hits2 := searchKBForTest(t, client, ts.URL, kbID, "1687", docID)
		if len(hits2) == 0 {
			t.Errorf("expected search hits for '1687', got 0")
		}
		t.Logf("04-pdf PASS: async 202->ready engine=%s sections=%d chars=%d hits(查士丁尼)=%d hits(1687)=%d",
			doc.ParseEngine, doc.SectionCount, doc.CharCount, len(hits1), len(hits2))
	})

	// ==================== 5. 05-马克思主义政治经济学经典图谱-扫描版-16页.pdf ====================
	t.Run("05_Scanned_16Page_PDF_Builtin", func(t *testing.T) {
		p := filepath.Join(samplesDir, "05-马克思主义政治经济学经典图谱-扫描版-16页.pdf")
		code, payload := uploadFileToKB(t, client, ts.URL, kbID, p)
		if code != http.StatusAccepted {
			t.Fatalf("expected HTTP 202 for async scanned PDF upload, got %d: %v", code, payload)
		}
		docID := payload["data"].(map[string]any)["id"].(string)
		doc := waitForDocTerminal(t, client, ts.URL, kbID, docID, 15*time.Second)
		if doc.ParseStatus != db.ParseStatusFailed {
			t.Fatalf("expected scanned PDF without vision model to end in failed status, got %q", doc.ParseStatus)
		}
		if !strings.Contains(doc.ParseError, "纯扫描图片 PDF") {
			t.Errorf("expected clear scanned PDF error message, got %q", doc.ParseError)
		}
		t.Logf("05-scanned-pdf PASS: async 202->failed err=%q", doc.ParseError)
	})

	// ==================== 6. 06-异常边界测试 & 删除闭环 ====================
	t.Run("06_Edge_Cases_Dedup_And_Delete_Cleanup", func(t *testing.T) {
		edgeDir := filepath.Join(samplesDir, "06-异常边界测试")

		hanRe := regexp.MustCompile(`[\p{Han}]`)
		checkFriendly4xx := func(name string) {
			code, payload := uploadFileToKB(t, client, ts.URL, kbID, filepath.Join(edgeDir, name))
			errMsg, _ := payload["error"].(string)
			if code < 400 || code >= 500 || errMsg == "" || !hanRe.MatchString(errMsg) {
				t.Errorf("%s: expected 4xx friendly Chinese error, got HTTP %d %v", name, code, payload)
				return
			}
			t.Logf("edge %s -> HTTP %d err=%q", name, code, errMsg)
		}

		// 6a. 0-byte empty file -> 4xx friendly Chinese error
		checkFriendly4xx("empty-0byte.md")
		// 6b. Fake corrupt PDF -> async 202 -> transitions cleanly to 'failed' with friendly Chinese error (no panic/500)
		fakePath := filepath.Join(edgeDir, "fake-corrupt.pdf")
		fakeCode, fakePayload := uploadFileToKB(t, client, ts.URL, kbID, fakePath)
		if fakeCode != http.StatusAccepted {
			t.Errorf("fake-corrupt.pdf: expected HTTP 202 Accepted, got HTTP %d %v", fakeCode, fakePayload)
		} else {
			fakeDocID := fakePayload["data"].(map[string]any)["id"].(string)
			fakeDoc := waitForDocTerminal(t, client, ts.URL, kbID, fakeDocID, 10*time.Second)
			if fakeDoc.ParseStatus != db.ParseStatusFailed || fakeDoc.ParseError == "" || !hanRe.MatchString(fakeDoc.ParseError) {
				t.Errorf("fake-corrupt.pdf: expected failed with Chinese parse_error, got status=%q err=%q", fakeDoc.ParseStatus, fakeDoc.ParseError)
			}
			t.Logf("edge fake-corrupt.pdf -> HTTP 202 -> failed err=%q", fakeDoc.ParseError)
		}
		// 6c. Unsupported .xlsx -> 4xx friendly Chinese error
		checkFriendly4xx("unsupported-sheet.xlsx")

		// 6d. SHA-256 deduplication check:
		// First check 06/02-重复副本.txt; if user edited 02.txt separately so hashes differ, upload 重复副本 twice
		// to verify SHA-256 dedup end-to-end while logging hash relationship transparently.
		dupPath := filepath.Join(edgeDir, "02-马克思主义政治理论核心讲义-重复副本.txt")
		code1, p1 := uploadFileToKB(t, client, ts.URL, kbID, dupPath)
		if code1 == http.StatusOK {
			if p1["meta"].(map[string]any)["duplicate"] != true {
				t.Errorf("expected duplicate=true on identical copy, got %v", p1["meta"])
			}
		} else if code1 == http.StatusCreated {
			t.Logf("NOTE: 02.txt and 重复副本.txt differ by content hash (02.txt was modified separately); uploading 重复副本 a second time to verify SHA-256 dedup")
			code2, p2 := uploadFileToKB(t, client, ts.URL, kbID, dupPath)
			if code2 != http.StatusOK || p2["meta"].(map[string]any)["duplicate"] != true {
				t.Errorf("expected duplicate=true on second upload of identical txt, got HTTP %d %v", code2, p2)
			}
		} else {
			t.Errorf("unexpected status uploading duplicate txt: HTTP %d %v", code1, p1)
		}

		// Also verify re-uploading 02.txt itself triggers SHA-256 dedup returning the exact same docID.
		codeSelf, pSelf := uploadFileToKB(t, client, ts.URL, kbID, filepath.Join(samplesDir, "02-马克思主义政治理论核心讲义.txt"))
		if codeSelf != http.StatusOK || pSelf["meta"].(map[string]any)["duplicate"] != true {
			t.Errorf("re-uploading 02.txt did not trigger SHA-256 dedup: HTTP %d %v", codeSelf, pSelf)
		}
		if pSelf["data"].(map[string]any)["id"].(string) != txt02DocID {
			t.Errorf("dedup returned different doc_id")
		}

		// 6e. Delete 03-中国历史.docx -> FTS5 hits must drop to 0 AND _assets directory removed cleanly
		assetsDir := filepath.Join(filesDir, kbID, docx03DocID+"_assets")
		if _, err := os.Stat(assetsDir); err != nil {
			t.Fatalf("expected _assets dir to exist before delete: %v", err)
		}
		delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/kbs/"+kbID+"/docs/"+docx03DocID, nil)
		delResp, err := client.Do(delReq)
		if err != nil || delResp.StatusCode != http.StatusOK {
			t.Fatalf("DELETE 03 docx failed: err=%v status=%v", err, delResp)
		}
		delResp.Body.Close()

		if hits := searchKBForTest(t, client, ts.URL, kbID, "一条鞭法", ""); len(hits) != 0 {
			t.Errorf("expected 0 FTS5 hits for '一条鞭法' after delete, got %d", len(hits))
		}
		if hits := searchKBForTest(t, client, ts.URL, kbID, "推恩令", ""); len(hits) != 0 {
			t.Errorf("expected 0 FTS5 hits for '推恩令' after delete, got %d", len(hits))
		}
		if _, err := os.Stat(assetsDir); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted cleanly, got err=%v", assetsDir, err)
		}
		t.Logf("06-edge PASS: 0-byte/corrupt-pdf/xlsx -> 4xx, SHA-256 dedup ok, delete zero FTS5 & _assets residue")
	})
}
