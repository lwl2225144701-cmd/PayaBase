package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

func TestParseMarkdownHeadingsAndCodeFence(t *testing.T) {
	md := "# 差旅制度\n\n总则说明。\n\n## 住宿标准\n\n```bash\n# 这不是标题，是代码注释\necho 500\n```\n\n一线城市上限 500 元。\n\n### 特殊说明\n\n旺季可上浮 20%。\n"

	doc, err := Parse("policy.md", []byte(md))
	if err != nil {
		t.Fatalf("Parse md failed: %v", err)
	}
	if doc.FileType != "md" {
		t.Fatalf("want md, got %s", doc.FileType)
	}
	if len(doc.Sections) != 3 {
		t.Fatalf("expected 3 sections (code fence comment must not split), got %d: %+v", len(doc.Sections), doc.Sections)
	}
	if doc.Sections[0].Heading != "差旅制度" {
		t.Errorf("sec 0 heading = %q", doc.Sections[0].Heading)
	}
	if doc.Sections[1].Heading != "差旅制度 > 住宿标准" {
		t.Errorf("sec 1 heading = %q", doc.Sections[1].Heading)
	}
	if !strings.Contains(doc.Sections[1].Content, "# 这不是标题") {
		t.Errorf("code comment lost from section 1: %q", doc.Sections[1].Content)
	}
	if doc.Sections[2].Heading != "差旅制度 > 住宿标准 > 特殊说明" {
		t.Errorf("sec 2 heading = %q", doc.Sections[2].Heading)
	}
}

func TestParseDocxHeadingsAndTable(t *testing.T) {
	xmlContent := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>员工手册</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>本手册适用于全体正式员工。</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading2"/></w:pPr>
      <w:r><w:t>差旅补贴表</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>城市等级</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>住宿上限</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>一线城市</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>500元/晚</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	if _, err := fw.Write([]byte(xmlContent)); err != nil {
		t.Fatalf("write xml: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	doc, err := Parse("handbook.docx", buf.Bytes())
	if err != nil {
		t.Fatalf("Parse docx failed: %v", err)
	}
	if len(doc.Sections) != 2 {
		t.Fatalf("expected 2 sections, got %d", len(doc.Sections))
	}
	if doc.Sections[1].Heading != "员工手册 > 差旅补贴表" {
		t.Errorf("unexpected heading: %q", doc.Sections[1].Heading)
	}
	if !strings.Contains(doc.ContentMD, "| 城市等级 | 住宿上限 |") || !strings.Contains(doc.ContentMD, "| 一线城市 | 500元/晚 |") {
		t.Errorf("markdown table not extracted cleanly:\n%s", doc.ContentMD)
	}
}

func TestParseMinimalPDFAndEmptyPDF(t *testing.T) {
	pdfBytes := buildMinimalPDF("Hello PayaBase V2")
	doc, err := Parse("spec.pdf", pdfBytes)
	if err != nil {
		t.Fatalf("Parse minimal PDF failed: %v", err)
	}
	if !strings.Contains(doc.ContentMD, "Hello PayaBase V2") {
		t.Errorf("unexpected PDF text: %q", doc.ContentMD)
	}

	emptyPDF := buildMinimalPDF("")
	_, err = Parse("scanned.pdf", emptyPDF)
	if !errors.Is(err, ErrEmptyContent) {
		t.Errorf("expected ErrEmptyContent for textless PDF, got %v", err)
	}
}

func TestParseUnsupportedExt(t *testing.T) {
	_, err := Parse("malware.exe", []byte("abc"))
	if !errors.Is(err, ErrUnsupportedType) {
		t.Errorf("expected ErrUnsupportedType, got %v", err)
	}
}

func TestParseMarkdownHTMLImagesNormalized(t *testing.T) {
	md := "# 记忆架构\n\n<div align=\"center\">\n  <img src=\"https://example.com/arch.png\" alt=\"系统架构图\" width=\"85%\"/>\n  <p>图 4.1 协同循环</p>\n</div>\n\n<strong>核心知识点回顾:</strong> 提出<sup>[1]</sup>与<u>重点</u>。\n\n```html\n<img src=\"keep-in-code.png\" /><strong>keep</strong>\n```\n"
	doc, err := Parse("arch.md", []byte(md))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if !strings.Contains(doc.ContentMD, "![系统架构图](https://example.com/arch.png)") {
		t.Errorf("HTML img not converted to Markdown:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "**核心知识点回顾:** 提出[1]与重点。") {
		t.Errorf("inline HTML strong/sup/u not converted cleanly:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "图 4.1 协同循环") || strings.Contains(doc.ContentMD, "<p>") {
		t.Errorf("caption <p> not unwrapped cleanly:\n%s", doc.ContentMD)
	}
	if strings.Contains(doc.ContentMD, `<div align="center">`) {
		t.Errorf("bare align div wrapper should be stripped:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, `<img src="keep-in-code.png" /><strong>keep</strong>`) {
		t.Errorf("code block HTML must stay untouched:\n%s", doc.ContentMD)
	}
}

func TestParseDocxEmbeddedImagesAndFallbackDedup(t *testing.T) {
	relsXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/>
</Relationships>`
	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
            xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
            xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
            xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
            xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"
            xmlns:v="urn:schemas-microsoft-com:vml">
  <w:body>
    <w:p>
      <w:r><w:t>架构示意图如下：</w:t></w:r>
      <w:r>
        <mc:AlternateContent>
          <mc:Choice>
            <w:drawing><wp:docPr name="Arch" descr="核心架构图"/><a:blip r:embed="rId5"/></w:drawing>
          </mc:Choice>
          <mc:Fallback>
            <w:pict><v:shape><v:imagedata r:id="rId5"/></v:shape></w:pict>
          </mc:Fallback>
        </mc:AlternateContent>
      </w:r>
    </w:p>
  </w:body>
</w:document>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string][]byte{
		"word/document.xml":            []byte(docXML),
		"word/_rels/document.xml.rels": []byte(relsXML),
		"word/media/image1.png":        {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
	} {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip %s: %v", name, err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatalf("write zip %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	doc, err := ParseWithOptions("with-img.docx", buf.Bytes(), ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
	})
	if err != nil {
		t.Fatalf("ParseWithOptions docx failed: %v", err)
	}
	if len(doc.Assets) != 1 {
		t.Fatalf("expected 1 deduplicated asset, got %d", len(doc.Assets))
	}
	if doc.Assets[0].Filename != "img_01.png" || doc.Assets[0].MIMEType != "image/png" {
		t.Errorf("unexpected asset metadata: %+v", doc.Assets[0])
	}
	wantImg := "![核心架构图](/api/kbs/kb1/docs/doc1/assets/img_01.png)"
	if strings.Count(doc.ContentMD, wantImg) != 1 {
		t.Errorf("expected exactly 1 image ref %q, got:\n%s", wantImg, doc.ContentMD)
	}
}

func TestParseHeadinglessAndHeuristicHeadings(t *testing.T) {
	// Case 1: Heuristic numbered headings (like RFC 8259) skip dotted TOC lines.
	rfcLike := "Table of Contents\n\n1.  Introduction . . . . . . . . . . . . 2\n2.  Grammar . . . . . . . . . . . . . . 4\n\n1.  Introduction\n\nJSON is a text format.\n\n1.1.  Conventions\n\nThe key words MUST and SHOULD.\n\n2.  JSON Grammar\n\nA JSON text is a sequence of tokens.\n"
	rfcDoc, err := Parse("rfc.txt", []byte(rfcLike))
	if err != nil {
		t.Fatalf("Parse rfc failed: %v", err)
	}
	if len(rfcDoc.Sections) < 3 {
		t.Fatalf("expected heuristic sections, got %d: %+v", len(rfcDoc.Sections), rfcDoc.Sections)
	}
	foundIntro := false
	foundSub := false
	for _, s := range rfcDoc.Sections {
		if strings.Contains(s.Heading, "1. Introduction") {
			foundIntro = true
		}
		if s.Heading == "1. Introduction > 1.1. Conventions" {
			foundSub = true
		}
	}
	if !foundIntro || !foundSub {
		t.Errorf("heuristic numbered headings not detected properly: %+v", rfcDoc.Outline)
	}

	// Case 2: Pure heading-less prose splits at ~1200 runes with preview headings.
	para := strings.Repeat("这是一段没有任何标题标记的会议讨论记录，用于测试无标题纯文本的自动分段与首句摘要。", 15)
	plain := para + "\n\n" + strings.Repeat("第二部分聚焦数据库选型与存储结构对比分析，重点评估写入放大和检索性能。", 15) + "\n\n" + strings.Repeat("第三部分讨论图片资源的磁盘分离存储与引用溯源方案。", 15)
	plainDoc, err := Parse("notes.txt", []byte(plain))
	if err != nil {
		t.Fatalf("Parse plain txt failed: %v", err)
	}
	if len(plainDoc.Sections) < 2 {
		t.Fatalf("expected heading-less prose to split into multiple chunks, got %d", len(plainDoc.Sections))
	}
	if !strings.HasPrefix(plainDoc.Sections[0].Heading, "第 1 段 · ") {
		t.Errorf("expected synthesized preview heading, got %q", plainDoc.Sections[0].Heading)
	}
}

func TestParseDocxSDTWrappedTable(t *testing.T) {
	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>Phase 1</w:t></w:r></w:p>
    <w:sdt>
      <w:sdtPr><w:alias w:val="TableWrapper"/></w:sdtPr>
      <w:sdtContent>
        <w:tbl>
          <w:tr>
            <w:tc><w:p><w:r><w:t>Feature</w:t></w:r></w:p></w:tc>
            <w:tc><w:p><w:r><w:t>Action Needed</w:t></w:r></w:p></w:tc>
          </w:tr>
          <w:tr>
            <w:tc><w:p><w:r><w:t>Clause Ordering</w:t></w:r></w:p></w:tc>
            <w:tc><w:p><w:r><w:t>Reorder sections</w:t></w:r></w:p></w:tc>
          </w:tr>
        </w:tbl>
      </w:sdtContent>
    </w:sdt>
  </w:body>
</w:document>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, _ := zw.Create("word/document.xml")
	_, _ = fw.Write([]byte(docXML))
	_ = zw.Close()

	doc, err := Parse("sdt.docx", buf.Bytes())
	if err != nil {
		t.Fatalf("Parse sdt docx failed: %v", err)
	}
	if !strings.Contains(doc.ContentMD, "| Feature | Action Needed |") || !strings.Contains(doc.ContentMD, "| Clause Ordering | Reorder sections |") {
		t.Errorf("table inside <w:sdt> was not extracted:\n%s", doc.ContentMD)
	}
}

func TestParsePDFViaMinerUHTTPBridge(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x01}
	b64PNG := base64.StdEncoding.EncodeToString(pngBytes)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": map[string]any{
				"paper": map[string]any{
					"md_content": "# Stereo Matching\n\nFormula $C(p, d)$.\n\n![Architecture](images/fig1.png)\n",
					"images": map[string]string{
						"fig1.png": b64PNG,
					},
				},
			},
		})
	}))
	defer ts.Close()

	pdfBytes := buildMinimalPDF("ignored by mineru mock")
	doc, err := ParseWithOptions("paper.pdf", pdfBytes, ParseOptions{
		Context:        context.Background(),
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser: PDFParserConfig{
			Mode:     PDFModeMinerU,
			Endpoint: ts.URL,
			APIKey:   "test-secret",
		},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions MinerU failed: %v", err)
	}
	if len(doc.Assets) != 1 || !bytes.Equal(doc.Assets[0].Data, pngBytes) {
		t.Fatalf("expected 1 extracted PNG asset, got %+v", doc.Assets)
	}
	if !strings.Contains(doc.ContentMD, "![Architecture](/api/kbs/kb1/docs/doc1/assets/img_01.png)") {
		t.Errorf("expected rewritten asset URL in markdown:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "Formula $C(p, d)$.") {
		t.Errorf("expected formula preserved:\n%s", doc.ContentMD)
	}
}

func TestParseDocxStylesXMLRevisionsAndTextboxIsolation(t *testing.T) {
	stylesXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:style w:type="paragraph" w:styleId="a3">
    <w:name w:val="heading 1"/>
    <w:pPr><w:outlineLvl w:val="0"/></w:pPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="customSub">
    <w:name w:val="Custom Subheading"/>
    <w:basedOn w:val="a4"/>
  </w:style>
  <w:style w:type="paragraph" w:styleId="a4">
    <w:name w:val="标题 2"/>
  </w:style>
</w:styles>`

	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="a3"/></w:pPr>
      <w:r><w:t>第一章 总则</w:t></w:r>
      <w:del><w:r><w:delText>已删除旧内容</w:delText><w:t>不该出现</w:t></w:r></w:del>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="customSub"/></w:pPr>
      <w:r><w:t>1.1 适用范围</w:t></w:r>
      <w:r><w:txbxContent><w:p><w:pPr><w:pStyle w:val="a3"/></w:pPr><w:r><w:t>文本框备注</w:t></w:r></w:p></w:txbxContent></w:r>
    </w:p>
    <w:p><w:r><w:t>全体员工均须遵守。</w:t></w:r></w:p>
  </w:body>
</w:document>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string][]byte{
		"word/styles.xml":   []byte(stylesXML),
		"word/document.xml": []byte(docXML),
	} {
		fw, _ := zw.Create(name)
		_, _ = fw.Write(content)
	}
	_ = zw.Close()

	doc, err := Parse("wps_zh.docx", buf.Bytes())
	if err != nil {
		t.Fatalf("Parse wps docx failed: %v", err)
	}
	if strings.Contains(doc.ContentMD, "不该出现") || strings.Contains(doc.ContentMD, "已删除旧内容") {
		t.Errorf("tracked deletion text leaked into output:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "# 第一章 总则") {
		t.Errorf("opaque styleId a3 was not resolved to H1:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "## 1.1 适用范围") {
		t.Errorf("basedOn styleId customSub was not kept at H2 (textbox pStyle may have overwritten it):\n%s", doc.ContentMD)
	}
}

func TestPDFCJKPunctuationAndTwoColumnSplit(t *testing.T) {
	// 1. CJK + punctuation with small gap (~2.5pt) must NOT insert an extra space.
	cjkGlyphs := []pdf.Text{
		{S: "中", X: 50, Y: 700, W: 10, FontSize: 10},
		{S: "文", X: 60.5, Y: 700, W: 10, FontSize: 10},
		{S: "，", X: 73.0, Y: 700, W: 10, FontSize: 10}, // gap=2.5pt > 1.6pt English thresh, < 5.5pt CJK thresh
		{S: "下", X: 83.5, Y: 700, W: 10, FontSize: 10},
		{S: "句", X: 94.0, Y: 700, W: 10, FontSize: 10},
	}
	gotCJK := reconstructPDFPageText(cjkGlyphs)
	if gotCJK != "中文，下句" {
		t.Errorf("expected no space before Chinese punctuation, got %q", gotCJK)
	}

	// 2. Interleaved 2-column page should read Left Column top-to-bottom, then Right Column top-to-bottom.
	var twoCol []pdf.Text
	for row := 0; row < 10; row++ {
		y := 700.0 - float64(row)*14.0
		// Left column at X=60..220
		twoCol = append(twoCol,
			pdf.Text{S: fmt.Sprintf("Left%d", row), X: 60, Y: y, W: 35, FontSize: 10},
			pdf.Text{S: "alpha", X: 100, Y: y, W: 30, FontSize: 10},
			pdf.Text{S: "beta", X: 135, Y: y, W: 28, FontSize: 10},
		)
		// Right column at X=320..480 (clean gutter around X=270)
		twoCol = append(twoCol,
			pdf.Text{S: fmt.Sprintf("Right%d", row), X: 320, Y: y, W: 40, FontSize: 10},
			pdf.Text{S: "gamma", X: 365, Y: y, W: 32, FontSize: 10},
			pdf.Text{S: "delta", X: 402, Y: y, W: 30, FontSize: 10},
		)
	}
	gotTwoCol := reconstructPDFPageText(twoCol)
	idxLeftEnd := strings.Index(gotTwoCol, "Left9")
	idxRightStart := strings.Index(gotTwoCol, "Right0")
	if idxLeftEnd < 0 || idxRightStart < 0 || idxLeftEnd > idxRightStart {
		t.Errorf("2-column separation failed (Left9=%d, Right0=%d):\n%s", idxLeftEnd, idxRightStart, gotTwoCol)
	}
}

func TestPDFPageHeadingsStillAllowHeuristicSubheadingsAndLongTableHeaderPreserved(t *testing.T) {
	// 1. Synthetic "## 第 1 页" should NOT suppress heuristic headings inside PDF text.
	pdfMD := "## 第 1 页\n\n第一章 总则\n\n这是总则说明。\n\n## 第 2 页\n\n1.1 架构设计\n\n这是架构细节。\n"
	secs := sectionizeMarkdown(pdfMD, defaultMaxSectionRunes)
	foundCh1 := false
	foundSub := false
	for _, s := range secs {
		if s.Heading == "第 1 页 > 第一章 总则" {
			foundCh1 = true
		}
		if s.Heading == "第 2 页 > 1.1 架构设计" {
			foundSub = true
		}
	}
	if !foundCh1 || !foundSub {
		t.Errorf("heuristic subheadings under synthetic PDF pages not detected: %+v", secs)
	}

	// 2. Splitting an oversized Markdown table preserves its 2 header rows in every continuation chunk.
	var tbl strings.Builder
	tbl.WriteString("# 参数表\n\n| 参数名 | 默认值 | 说明 |\n| --- | --- | --- |\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&tbl, "| param_%02d | %d | 这是用于测试超长表格自动切分时表头保留机制的参数说明行内容 |\n", i, i*10)
	}
	tblSecs := sectionizeMarkdown(tbl.String(), 600)
	if len(tblSecs) < 3 {
		t.Fatalf("expected long table to split into >=3 chunks, got %d", len(tblSecs))
	}
	for idx, sec := range tblSecs {
		if !strings.Contains(sec.Content, "| 参数名 | 默认值 | 说明 |") || !strings.Contains(sec.Content, "| --- | --- | --- |") {
			t.Errorf("chunk %d lost table header:\n%s", idx, sec.Content)
		}
	}

	// 3. VLM array content extraction compatibility.
	arrJSON := json.RawMessage(`[{"type":"text","text":"# Title"},{"type":"text","text":"Body text"}]`)
	if got := extractVLMMessageText(arrJSON); got != "# Title\nBody text" {
		t.Errorf("extractVLMMessageText array failed: got %q", got)
	}
}

func TestAdaptivePDFQualityAndAutoRouting(t *testing.T) {
	// 1. Clean digital PDF stays on builtin Go (0 external calls).
	cleanCalls := 0
	mockService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanCalls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"markdown": "# Enhanced Output\n\nRecovered text from MinerU.",
		})
	}))
	defer mockService.Close()

	cleanPDF := buildMinimalPDF("PayaBase clean digital PDF with normal English text and spaces.")
	parsed, err := ParseWithOptions("clean.pdf", cleanPDF, ParseOptions{
		PDFParser: PDFParserConfig{
			Mode:           PDFModeAuto,
			FallbackEngine: PDFFallbackMinerU,
			Endpoint:       mockService.URL,
		},
	})
	if err != nil {
		t.Fatalf("clean auto parse failed: %v", err)
	}
	if cleanCalls != 0 {
		t.Errorf("expected 0 external calls for clean digital PDF, got %d", cleanCalls)
	}
	if parsed.EngineUsed != PDFModeBuiltin {
		t.Errorf("expected EngineUsed=builtin, got %q", parsed.EngineUsed)
	}

	// 2. Scanned (empty text layer) PDF automatically escalates to MinerU without manual switching.
	scannedPDF := buildMinimalPDF("")
	parsedScan, err := ParseWithOptions("scan.pdf", scannedPDF, ParseOptions{
		PDFParser: PDFParserConfig{
			Mode:           PDFModeAuto,
			FallbackEngine: PDFFallbackMinerU,
			Endpoint:       mockService.URL,
		},
	})
	if err != nil {
		t.Fatalf("scanned auto parse failed: %v", err)
	}
	if cleanCalls != 1 {
		t.Errorf("expected 1 auto-escalated external call for scanned PDF, got %d", cleanCalls)
	}
	if parsedScan.EngineUsed != PDFModeMinerU || !strings.Contains(parsedScan.ContentMD, "Recovered text from MinerU") {
		t.Errorf("expected auto-upgrade to mineru, got engine=%q md=%q", parsedScan.EngineUsed, parsedScan.ContentMD)
	}

	// 3. Quality assessor detects garbled math/formula glyphs and glued English words.
	garbledReport := AssessPDFBuiltinQuality(pdfExtractStats{
		Markdown:       "Formula output: \ufffd(p;\ufffdp)=\ufffd\ufffdXq2 pw(p;q)Fi-1q\ufffd\ufffdDi-1q\ufffddp",
		TotalPages:     1,
		ExtractedPages: 1,
	})
	if !garbledReport.NeedsUpgrade {
		t.Errorf("expected NeedsUpgrade=true for garbled U+FFFD formula text, got %+v", garbledReport)
	}

	gluedReport := AssessPDFBuiltinQuality(pdfExtractStats{
		Markdown:       "performedtemporalcostaggregationmatchesaredeterminedusingthewinnertakesall and thealgorithmdeterminesanothersetofmatches and disparityestimatescanbeusedtoguide",
		TotalPages:     1,
		ExtractedPages: 1,
	})
	if !gluedReport.NeedsUpgrade {
		t.Errorf("expected NeedsUpgrade=true for severely glued academic PDF text, got %+v", gluedReport)
	}

	// 4. Graceful degradation: if fallback errors on a degraded-but-readable PDF, keep builtin text.
	failingService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
	}))
	defer failingService.Close()

	gluedPDF := buildMinimalPDF("performedtemporalcostaggregationmatchesaredeterminedusingthewinnertakesall thealgorithmdeterminesanothersetofmatches disparityestimatescanbeusedtoguidematching")
	degraded, err := ParseWithOptions("glued.pdf", gluedPDF, ParseOptions{
		PDFParser: PDFParserConfig{
			Mode:           PDFModeAuto,
			FallbackEngine: PDFFallbackMinerU,
			Endpoint:       failingService.URL,
		},
	})
	if err != nil {
		t.Fatalf("expected graceful fallback to builtin when enhanced engine fails on readable PDF, got err=%v", err)
	}
	if degraded.EngineUsed != PDFModeBuiltin {
		t.Errorf("expected EngineUsed=builtin on graceful fallback, got %q", degraded.EngineUsed)
	}

	// 5. Friendly Chinese error detection when default model does not support images.
	if !isVisionUnsupportedResponse(400, `{"error":{"message":"This model does not support image_url inputs"}}`) {
		t.Errorf("expected image_url 400 error to be recognized as vision-unsupported")
	}
	if isVisionUnsupportedResponse(500, `internal server error`) {
		t.Errorf("500 server error must not be misclassified as vision-unsupported")
	}
}

// buildMinimalPDF constructs a valid single-page PDF 1.4 binary in memory.
func buildMinimalPDF(text string) []byte {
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
