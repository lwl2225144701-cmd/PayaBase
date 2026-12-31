package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func acceptanceSamplesDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "acceptance-samples")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("acceptance-samples directory not found (%v), skipping", err)
	}
	return dir
}

func TestAcceptanceParserDeepChecks(t *testing.T) {
	dir := acceptanceSamplesDir(t)

	t.Run("01_long_table_split_preserves_header", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(dir, "01-人工智能工程与大模型技术全景.md"))
		if err != nil {
			t.Fatalf("read 01 md: %v", err)
		}
		// Force section 2 (3,352 runes) to split into multiple chunks to prove every chunk retains the table header.
		md := normalizeHTMLImages(normalizeText(string(raw)))
		secs := sectionizeMarkdown(md, 1500)
		var tableChunks int
		for _, s := range secs {
			if strings.Contains(s.Heading, "技术全景对照表") {
				tableChunks++
				if !strings.Contains(s.Content, "| 编号 | 技术项 | 核心机制 |") {
					t.Errorf("table continuation chunk %q lost header:\n%s", s.Heading, s.Content[:min(200, len(s.Content))])
				}
			}
		}
		if tableChunks < 2 {
			t.Fatalf("expected forced split to produce >=2 table chunks, got %d", tableChunks)
		}
		joined := ""
		for _, s := range secs {
			joined += s.Content + "\n"
		}
		if !strings.Contains(joined, "| 23 | Checkpoint 持久化 |") || !strings.Contains(joined, "| 40 | 零外部依赖单二进制 |") {
			t.Errorf("forced table split dropped table rows")
		}
		t.Logf("01 forced split (maxRunes=1500): table_chunks=%d, all chunks retained GFM table header", tableChunks)
	})

	t.Run("03_docx_wdel_verified_in_xml_and_stripped", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(dir, "03-中国历史通览与制度演进.docx"))
		if err != nil {
			t.Fatalf("read 03 docx: %v", err)
		}
		// Confirm the sample's word/document.xml really embeds <w:del> around the forbidden sentence.
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatalf("open docx zip: %v", err)
		}
		var docXML string
		for _, f := range zr.File {
			if f.Name == "word/document.xml" {
				rc, err := f.Open()
				if err != nil {
					t.Fatalf("open document.xml: %v", err)
				}
				b, _ := io.ReadAll(rc)
				rc.Close()
				docXML = string(b)
				break
			}
		}
		if !strings.Contains(docXML, "<w:del") || !strings.Contains(docXML, "汉武帝曾废除全部郡县改为全面分封") {
			t.Fatalf("expected sample 03 docx word/document.xml to contain <w:del> test fixture")
		}

		parsed, err := Parse("03-中国历史通览与制度演进.docx", raw)
		if err != nil {
			t.Fatalf("parse 03 docx: %v", err)
		}
		if len(parsed.Assets) != 3 {
			t.Errorf("expected 3 assets, got %d", len(parsed.Assets))
		}
		for _, s := range parsed.Sections {
			if strings.Contains(s.Heading, "1.2") && strings.Contains(s.Content, "汉武帝曾废除全部郡县改为全面分封") {
				t.Errorf("<w:del> leaked into section 1.2: %s", s.Content)
			}
		}
		t.Logf("03 docx parsed: sections=%d assets=%d", len(parsed.Sections), len(parsed.Assets))
	})

	t.Run("04_western_history_pdf_quality", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(dir, "04-西方历史与现代文明演进-电子版.pdf"))
		if err != nil {
			t.Fatalf("read 04 pdf: %v", err)
		}
		parsed, err := Parse("04-西方历史与现代文明演进-电子版.pdf", raw)
		if err != nil {
			t.Fatalf("parse 04 pdf: %v", err)
		}
		if strings.ContainsRune(parsed.ContentMD, '\ufffd') {
			t.Errorf("04 pdf output contains Unicode replacement character U+FFFD")
		}
		badSpaceRe := regexp.MustCompile(`[\p{Han}] [，。！？：；、）》」】”]`)
		if bad := badSpaceRe.FindAllString(parsed.ContentMD, 10); len(bad) > 0 {
			t.Errorf("spurious spaces before Chinese punctuation: %v", bad)
		}
		if !strings.Contains(parsed.ContentMD, "查士丁尼") {
			t.Errorf("missing expected keyword '查士丁尼'")
		}
		if !strings.Contains(parsed.ContentMD, "1687") {
			t.Errorf("missing expected keyword '1687'")
		}
		var headings []string
		for _, s := range parsed.Sections {
			headings = append(headings, s.Heading)
		}
		t.Logf("04 pdf parsed: sections=%d chars=%d headings=%v",
			len(parsed.Sections), len([]rune(parsed.ContentMD)), headings)
	})

	t.Run("05_scanned_pdf_16pages_vlm_truncation", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(dir, "05-马克思主义政治经济学经典图谱-扫描版-16页.pdf"))
		if err != nil {
			t.Fatalf("read 05 pdf: %v", err)
		}
		totalPages := probePDFPageCount(raw)
		if totalPages != 16 {
			t.Fatalf("want real totalPages=16, got %d", totalPages)
		}

		// Builtin mode must clearly report scanned PDF.
		_, err = Parse("05-马克思主义政治经济学经典图谱-扫描版-16页.pdf", raw)
		if err == nil || !strings.Contains(err.Error(), "纯扫描图片 PDF") {
			t.Fatalf("expected scanned PDF hint in builtin mode, got err=%v", err)
		}

		// VLM mode with default MaxPages=12 against a mock VLM server must render 12 pages
		// and append the truncation notice for 16 pages.
		if DetectPDFRenderer() == "none" {
			t.Skip("no local PDF renderer available for VLM test")
		}
		var calls atomic.Int32
		mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"content": []map[string]string{
								{"type": "text", "text": "### 政治经济学图谱页\n\n> **[图示说明]** 第 " + string(rune('0'+(n%10))) + " 页资本循环示意图"},
							},
						},
					},
				},
			})
		}))
		defer mockVLM.Close()

		parsed, err := ParseWithOptions("05-马克思主义政治经济学经典图谱-扫描版-16页.pdf", raw, ParseOptions{
			Context: context.Background(),
			PDFParser: PDFParserConfig{
				Mode:      PDFModeVLM,
				Endpoint:  mockVLM.URL,
				ModelName: "mock-vlm",
				MaxPages:  12,
			},
		})
		if err != nil {
			t.Fatalf("VLM parse failed: %v", err)
		}
		if gotCalls := calls.Load(); gotCalls != 12 {
			t.Errorf("expected exactly 12 VLM page calls (MaxPages=12), got %d", gotCalls)
		}
		wantNotice := "当前文档共 16 页，按 VLM 解析页数上限已解析前 12 页"
		if !strings.Contains(parsed.ContentMD, wantNotice) {
			t.Errorf("expected VLM truncation notice %q in output, got tail:\n%s",
				wantNotice, parsed.ContentMD[max(0, len(parsed.ContentMD)-300):])
		}
	})

	t.Run("04_adaptive_auto_stays_on_builtin_zero_external_calls", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(dir, "04-西方历史与现代文明演进-电子版.pdf"))
		if err != nil {
			t.Fatalf("read 04 pdf: %v", err)
		}
		var calls atomic.Int32
		mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Error(w, "should not be called for clean digital PDF", http.StatusInternalServerError)
		}))
		defer mockVLM.Close()

		parsed, err := ParseWithOptions("04-西方历史与现代文明演进-电子版.pdf", raw, ParseOptions{
			Context: context.Background(),
			PDFParser: PDFParserConfig{
				Mode:           PDFModeAuto,
				FallbackEngine: PDFFallbackVLM,
				Endpoint:       mockVLM.URL,
				ModelName:      "mock-vlm",
			},
		})
		if err != nil {
			t.Fatalf("adaptive auto parse on clean 04 pdf failed: %v", err)
		}
		if calls.Load() != 0 {
			t.Errorf("expected 0 external calls on clean digital 04 pdf, got %d", calls.Load())
		}
		if parsed.EngineUsed != PDFModeBuiltin {
			t.Errorf("expected EngineUsed=builtin, got %q", parsed.EngineUsed)
		}
	})
}
