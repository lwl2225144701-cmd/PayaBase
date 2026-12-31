package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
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
	cjkGlyphs := []pdfGlyph{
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
	var twoCol []pdfGlyph
	for row := 0; row < 10; row++ {
		y := 700.0 - float64(row)*14.0
		// Left column at X=60..220
		twoCol = append(twoCol,
			pdfGlyph{S: fmt.Sprintf("Left%d", row), X: 60, Y: y, W: 35, FontSize: 10},
			pdfGlyph{S: "alpha", X: 100, Y: y, W: 30, FontSize: 10},
			pdfGlyph{S: "beta", X: 135, Y: y, W: 28, FontSize: 10},
		)
		// Right column at X=320..480 (clean gutter around X=270)
		twoCol = append(twoCol,
			pdfGlyph{S: fmt.Sprintf("Right%d", row), X: 320, Y: y, W: 40, FontSize: 10},
			pdfGlyph{S: "gamma", X: 365, Y: y, W: 32, FontSize: 10},
			pdfGlyph{S: "delta", X: 402, Y: y, W: 30, FontSize: 10},
		)
	}
	gotTwoCol := reconstructPDFPageText(twoCol)
	idxLeftEnd := strings.Index(gotTwoCol, "Left9")
	idxRightStart := strings.Index(gotTwoCol, "Right0")
	if idxLeftEnd < 0 || idxRightStart < 0 || idxLeftEnd > idxRightStart {
		t.Errorf("2-column separation failed (Left9=%d, Right0=%d):\n%s", idxLeftEnd, idxRightStart, gotTwoCol)
	}
}

func TestPDFSingleColumnPerCharResumeNeverSplitsIntoTwoColumns(t *testing.T) {
	// Helper that emits one individual pdfGlyph per rune (matching PDFium's per-character output).
	emitLine := func(dst *[]pdfGlyph, text string, startX, y, fs float64) {
		x := startX
		sawSpace := false
		for _, r := range text {
			adv := fs
			w := fs * 0.82
			if r < 128 {
				adv = fs * 0.56
				w = fs * 0.48
			}
			if r == ' ' {
				x += adv
				sawSpace = true
				continue
			}
			*dst = append(*dst, pdfGlyph{
				S:           string(r),
				X:           x,
				Y:           y,
				W:           w,
				FontSize:    fs,
				SpaceBefore: sawSpace,
				TightBox:    true,
			})
			sawSpace = false
			x += adv
		}
	}

	var glyphs []pdfGlyph
	// Heading
	emitLine(&glyphs, "个人简历与工程项目经历", 56, 760, 16)

	// 2-column profile table (4 rows, wide span X=56..470 — must become GFM table, NOT 2-column split!)
	tableRows := [][2]string{
		{"姓名", "林致远（高级后端与 AI 系统工程师）"},
		{"技术方向", "Go 分布式存储、SQLite FTS5 全文检索、Agent 工程架构"},
		{"工作年限", "八年全栈与基础架构研发经验，主导单二进制知识库引擎"},
		{"核心项目", "PayaBase 轻量级可核验知识工作台与多模态解析流水线"},
	}
	y := 730.0
	for _, row := range tableRows {
		emitLine(&glyphs, row[0], 56, y, 10)
		emitLine(&glyphs, row[1], 180, y, 10)
		y -= 16
	}

	// 12 long single-column bullet lines (~40 chars each spanning X=56..460, crossing center line at ~258).
	// Previously, 1 glyph out of 40 (~2.5% <= 3%) touched the center gutter and caused a false 2-column split!
	bullets := []string{
		"· 主导设计零外部依赖的文档解析管线，支持跨平台纯 Go 内嵌版 PDFium 与智能视觉模型兜底机制",
		"· 实现基于 SQLite 预分词二元组的毫秒级全文检索，覆盖中文单字多字查询与精准行号引用锚点定位",
		"· 构建固定并发后台异步解析协程池，完善删除竞态保护、临时图片目录原子替换与重启自动恢复能力",
		"· 重构前端文档阅读抽屉，提供原件内联预览、全屏左右对照视图与引用页码自动同步跳转体验升级",
		"· 设计跨页页眉页脚与孤立页码去噪算法，结合字号中位数还原标题层级并彻底消除正文与标题粘连",
		"· 建立六组多模态端到端自动化验收体系，覆盖长表切分保表头、修订删除防泄漏与边界异常容错校验",
		"· 优化双栏学术论文竖向中缝行级检测，严格区分连续正文跨越中线与真实双栏多段文章的排版边界",
		"· 搭建原生调用追踪与双层回归评测平台，量化首字延迟、引用核验率、幻觉拦截数与核心事实覆盖率",
		"· 推动前后端一体化单二进制交付，确保在无网络与低配办公终端环境下依然具备极速启动与稳定表现",
		"· 主导团队代码评审与性能压测规范，将长文档入库耗时与内存峰值控制在轻量桌面应用合理区间之内",
	}
	y -= 10
	for _, b := range bullets {
		emitLine(&glyphs, b, 56, y, 10)
		y -= 15
	}

	// Explicitly confirm splitTwoColumnRegions rejects this single-column per-char page.
	if _, split := splitTwoColumnRegions(glyphs); split {
		t.Fatalf("splitTwoColumnRegions falsely classified per-character single-column resume as 2-column!")
	}

	md := reconstructPDFPageText(glyphs)
	// Table must be cleanly restored as GFM Markdown table with intact right column.
	if !strings.Contains(md, "| 姓名 | 林致远（高级后端与 AI 系统工程师） |") ||
		!strings.Contains(md, "| --- | --- |") ||
		!strings.Contains(md, "| 核心项目 | PayaBase 轻量级可核验知识工作台与多模态解析流水线 |") {
		t.Errorf("expected intact 2-column Markdown table in single-column resume, got:\n%s", md)
	}
	// Every bullet line must stay intact end-to-end (right half must NOT be sliced off to the bottom).
	for _, b := range bullets {
		if !strings.Contains(md, b) {
			t.Errorf("bullet line was truncated or split:\nwant: %s\ngot:\n%s", b, md)
		}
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

func TestPDFHeaderFooterDenoiseAndLargeFontHeadingSplit(t *testing.T) {
	// 1. Cross-page repeated headers/footers (>=40% on >=3 pages) and standalone page numbers are removed.
	pages := []string{
		"PayaBase 技术白皮书\n第 1 页\n\n### 文档目录\n\n这是第一页正文，记录了 1687 年经典物理定律。\n\n机密内部资料 · 第 1 页\n1",
		"PayaBase 技术白皮书\n2 / 4\n\n这是第二页核心架构分析，详细说明检索与存储。\n\n机密内部资料 · 第 2 页\n- 2 -",
		"PayaBase 技术白皮书\n\n这是第三页评测体系设计。\n\n机密内部资料 · 第 3 页\nPage 3 of 4",
		"PayaBase 技术白皮书\n\n这是第四页总结与展望。\n\n4",
	}
	cleaned := denoisePDFPages(pages)
	joined := strings.Join(cleaned, "\n---\n")

	for _, noise := range []string{"PayaBase 技术白皮书", "机密内部资料", "第 1 页", "2 / 4", "- 2 -", "Page 3 of 4"} {
		if strings.Contains(joined, noise) {
			t.Errorf("expected repeated header/footer/page number %q to be stripped, got:\n%s", noise, joined)
		}
	}
	// Genuine body facts and years (like 1687) must remain intact.
	for _, keep := range []string{"文档目录", "1687", "核心架构分析", "评测体系设计", "总结与展望"} {
		if !strings.Contains(joined, keep) {
			t.Errorf("expected genuine body text %q to be preserved, got:\n%s", keep, joined)
		}
	}

	// 2. Large-font heading line (>= 1.22x median body font size) must NOT glue to the next body line
	// and must automatically become a standalone "### 标题" block.
	glyphs := []pdfGlyph{
		// Large heading (16pt) at Y=720: "文档目录"
		{S: "文档目录", X: 72, Y: 720, W: 64, FontSize: 16},
		// Immediate body line (10pt) with tight vertical gap (dy=13 < 1.55*16 -> would glue without heading check!)
		{S: "本目录按工程模块与知识域依次展开，", X: 72, Y: 707, W: 160, FontSize: 10},
		{S: "帮助读者快速定位架构规范与核心条款。", X: 72, Y: 694, W: 180, FontSize: 10},
		{S: "系统采用零依赖单二进制形态部署。", X: 72, Y: 681, W: 160, FontSize: 10},
		// Another large heading (15pt) right after body text
		{S: "系统总体架构", X: 72, Y: 660, W: 90, FontSize: 15},
		{S: "所有数据保存在本地 SQLite 数据库中。", X: 72, Y: 648, W: 170, FontSize: 10},
	}

	md := reconstructLinearGlyphs(glyphs)
	if strings.Contains(md, "文档目录本目录") {
		t.Fatalf("large-font heading glued to following body line:\n%s", md)
	}
	if !strings.Contains(md, "### 文档目录\n\n本目录按工程模块与知识域依次展开") {
		t.Errorf("expected standalone '### 文档目录' separated from body paragraph, got:\n%s", md)
	}
	if !strings.Contains(md, "\n\n### 系统总体架构\n\n所有数据保存在本地") {
		t.Errorf("expected standalone '### 系统总体架构' separated from preceding & following text, got:\n%s", md)
	}
}

func TestPDFTwoColumnTableBulletsAndCorruptSafety(t *testing.T) {
	// 1. Disordered stream glyphs forming a 2-column table must be sorted visually and restored to a GFM Markdown table.
	tableGlyphs := []pdfGlyph{
		// Deliberately out-of-order stream (Row 2 before Row 0, right column before left column)
		{S: "SQLite FTS5", X: 220, Y: 672, W: 70, FontSize: 10},
		{S: "检索底座", X: 72, Y: 672, W: 40, FontSize: 10},
		{S: "模块", X: 72, Y: 700, W: 24, FontSize: 10},
		{S: "实现方案", X: 220, Y: 700, W: 45, FontSize: 10},
		{S: "PDF 解析", X: 72, Y: 686, W: 45, FontSize: 10},
		{S: "PDFium WASM", X: 220, Y: 686, W: 75, FontSize: 10},
	}
	tableMD := reconstructPDFPageText(tableGlyphs)
	wantTable := "| 模块 | 实现方案 |\n| --- | --- |\n| PDF 解析 | PDFium WASM |\n| 检索底座 | SQLite FTS5 |"
	if !strings.Contains(tableMD, wantTable) {
		t.Errorf("expected GFM Markdown table:\n%s\ngot:\n%s", wantTable, tableMD)
	}

	// 2. Middot (·) / circle bullets and short titles must NOT glue onto adjacent lines.
	bulletGlyphs := []pdfGlyph{
		{S: "一、核心特性", X: 72, Y: 720, W: 64, FontSize: 11},
		{S: "· 零 CGO 单二进制跨平台部署", X: 72, Y: 706, W: 140, FontSize: 10},
		{S: "· 内置 WASM 版 PDFium 解析引擎", X: 72, Y: 693, W: 150, FontSize: 10},
		{S: "● 支持双栏排版与表格自动还原", X: 72, Y: 680, W: 145, FontSize: 10},
		{S: "1. 默认纯 Go 毫秒级解析清晰电子版", X: 72, Y: 667, W: 165, FontSize: 10},
	}
	bulletMD := reconstructPDFPageText(bulletGlyphs)
	if strings.Contains(bulletMD, "核心特性·") || strings.Contains(bulletMD, "部署·") || strings.Contains(bulletMD, "引擎●") {
		t.Fatalf("bullet items or short title glued together:\n%s", bulletMD)
	}
	for _, wantLine := range []string{
		"一、核心特性\n\n· 零 CGO 单二进制跨平台部署",
		"· 零 CGO 单二进制跨平台部署\n\n· 内置 WASM 版 PDFium 解析引擎",
		"● 支持双栏排版与表格自动还原\n\n1. 默认纯 Go 毫秒级解析清晰电子版",
	} {
		if !strings.Contains(bulletMD, wantLine) {
			t.Errorf("expected clean paragraph break %q in:\n%s", wantLine, bulletMD)
		}
	}

	// 3. Corrupt / non-PDF inputs must return clear Chinese error and never panic.
	for _, bad := range [][]byte{
		[]byte("NOT A PDF AT ALL"),
		[]byte("%PDF-1.4\ncorrupted garbage body without valid xref or trailer"),
	} {
		_, err := Parse("corrupt.pdf", bad)
		if err == nil {
			t.Errorf("expected error for corrupt PDF %q, got nil", string(bad))
		} else if !strings.Contains(err.Error(), "PDF") {
			t.Errorf("expected clear PDF error message, got %q", err.Error())
		}
	}
}

func TestPDFiumRender16PageScannedPDF(t *testing.T) {
	if got := DetectPDFRenderer(); got != "pdfium_wasm" {
		t.Fatalf("expected DetectPDFRenderer() == pdfium_wasm, got %q", got)
	}

	samplePath := filepath.Join("..", "..", "acceptance-samples", "05-马克思主义政治经济学经典图谱-扫描版-16页.pdf")
	raw, err := os.ReadFile(samplePath)
	if err != nil {
		t.Skipf("acceptance sample not found (%v), skipping 16-page render check", err)
	}

	if pages := probePDFPageCountWithPDFium(raw); pages != 16 {
		t.Fatalf("expected probePDFPageCountWithPDFium == 16, got %d", pages)
	}

	pngs, totalPages, err := renderPDFPagesWithPDFium(context.Background(), raw, 2)
	if err != nil {
		t.Fatalf("renderPDFPagesWithPDFium failed: %v", err)
	}
	if totalPages != 16 {
		t.Errorf("expected totalPages=16, got %d", totalPages)
	}
	if len(pngs) != 2 {
		t.Fatalf("expected 2 rendered PNG pages (maxPages=2), got %d", len(pngs))
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	for i, b := range pngs {
		if len(b) < 64 || !bytes.HasPrefix(b, pngSig) {
			t.Errorf("rendered page %d is not a valid PNG (len=%d)", i+1, len(b))
		}
	}
}

// buildMinimalPDF constructs a valid single-page PDF 1.4 binary in memory.
func buildMinimalPDF(text string) []byte {
	stream := ""
	if text != "" {
		stream = fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	}
	return buildMinimalPDFStream(stream)
}

func buildMinimalPDFStream(stream string) []byte {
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

func TestPDFTightLeadingQuotesStayOnOwnLine(t *testing.T) {
	// Part 1: End-to-end real PDFium extraction on a tight-leading multi-line list (10pt font, 10.5pt leading)
	// containing double quotes ("), single quotes ('), asterisks (*), and carets (^).
	// Previously FPDFText_GetCharBox midpoint placed '"' ~5.5pt above lowercase letters, causing '"' on line N+1
	// to drift upward into words on line N (e.g. `S " emaphore`, `La " ngChain`).
	stream := strings.Join([]string{
		"BT /F1 10 Tf 1 0 0 1 72 720 Tm (- Using Semaphore for concurrency control) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 709.5 Tm (- Built \"LangChain\" workflow and \"Agent\" tools) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 699 Tm (- Support \"RAG\" search with 'strict' *fast* ^1 mode) Tj ET",
	}, "\n")
	rawPDF := buildMinimalPDFStream(stream)

	doc, err := Parse("tight-leading-quotes.pdf", rawPDF)
	if err != nil {
		t.Fatalf("Parse tight-leading PDF failed: %v", err)
	}

	if !strings.Contains(doc.ContentMD, "Semaphore") {
		t.Errorf("expected intact 'Semaphore' without quote intrusion, got:\n%s", doc.ContentMD)
	}
	if strings.Contains(doc.ContentMD, `S " emaphore`) || strings.Contains(doc.ContentMD, `S"emaphore`) {
		t.Errorf("quote drifted upward into Semaphore:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, `"LangChain"`) {
		t.Errorf("expected intact '\"LangChain\"' on its own line, got:\n%s", doc.ContentMD)
	}
	if strings.Contains(doc.ContentMD, `La " ngChain`) || strings.Contains(doc.ContentMD, `La"ngChain`) {
		t.Errorf("quote drifted upward into LangChain:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, `"Agent"`) || !strings.Contains(doc.ContentMD, `"RAG"`) {
		t.Errorf("expected '\"Agent\"' and '\"RAG\"' to stay intact on their own lines, got:\n%s", doc.ContentMD)
	}

	// Verify PDFium baseline Y consistency directly on extracted glyphs:
	// all characters on line 2 (including '"') must share the exact same baseline Y (~709.5).
	pages, _, err := extractGlyphsWithPDFium(rawPDF)
	if err != nil || len(pages) != 1 {
		t.Fatalf("extractGlyphsWithPDFium failed: err=%v pages=%d", err, len(pages))
	}
	for _, g := range pages[0].Glyphs {
		if g.S == `"` {
			dLine2 := math.Abs(g.Y - 709.5)
			dLine3 := math.Abs(g.Y - 699.0)
			if math.Min(dLine2, dLine3) > 0.5 {
				t.Errorf("expected quote glyph baseline Y near 709.5 or 699.0, got %.3f", g.Y)
			}
		}
	}

	// Part 2: Direct glyph-level regression test for nearest-neighbor row clustering in orderGlyphsReadingFlow.
	// Simulate tight leading (7.5pt between lines at Y=507.5 and Y=500.0, fs=10pt, tol=4.2pt) where '"'
	// has a +3.5pt vertical offset (Y=503.5): dist to line 1 = 4.0 <= 4.2, dist to line 2 = 3.5 <= 4.2.
	// First-match clustering previously broke on line 1 and injected '"' into "Semaphore" / "LangChain";
	// nearest-neighbor clustering must keep '"' on line 2.
	var synthetic []pdfGlyph
	emitTight := func(y float64, text string, quoteYOffset float64) {
		x := 72.0
		spaceNext := false
		for _, r := range text {
			if r == ' ' {
				spaceNext = true
				x += 3.5
				continue
			}
			gy := y
			if r == '"' {
				gy = y + quoteYOffset
			}
			w := 5.5
			if r == '"' {
				w = 3.5
			}
			synthetic = append(synthetic, pdfGlyph{
				S:           string(r),
				X:           x,
				Y:           gy,
				W:           w,
				FontSize:    10,
				SpaceBefore: spaceNext,
				TightBox:    true,
			})
			spaceNext = false
			x += w + 0.5
		}
	}
	emitTight(507.5, "- Use Semaphore to limit workers", 0)
	emitTight(500.0, `- Run "LangChain" with "Semaphore" pool`, 3.5)

	md := reconstructPDFPageText(synthetic)
	lines := strings.Split(md, "\n\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 separate list lines, got %d:\n%s", len(lines), md)
	}
	if strings.Contains(lines[0], `"`) || !strings.Contains(lines[0], "Semaphore") {
		t.Errorf("line 1 was polluted by quote from line 2: %q", lines[0])
	}
	if !strings.Contains(lines[1], `"LangChain"`) || !strings.Contains(lines[1], `"Semaphore"`) {
		t.Errorf("line 2 lost its quotes or broke words: %q", lines[1])
	}
}

func TestPDFTableWrappedAndVerticallyCenteredCells(t *testing.T) {
	// Reproduce a 2-column PDF table where:
	// - Row 0 (header) and Row 1 are full 2-column rows establishing [colXStart, colXEnd] anchors
	// - Row 2 is a top-aligned cell with a single-column continuation line below it (Situation A)
	// - Row 3 (last row) has a right column wrapped onto 2 lines ("智能体开发、知识库构建、多租户隔离、代码生" + "成")
	//   while the left column ("核心能力") is vertically centered between those two lines (Situation B),
	//   which previously detached from the table and scrambled into "...代码生核心能力成"
	// - Followed by a full-width body paragraph and a large-font heading that must NOT be pulled into the table.
	glyphs := []pdfGlyph{
		// Row 0 (header, Y=700)
		{S: "项目维度", X: 72, Y: 700, W: 40, FontSize: 10},
		{S: "详细说明", X: 180, Y: 700, W: 40, FontSize: 10},

		// Row 1 (full 2-col row, Y=676)
		{S: "部署形态", X: 72, Y: 676, W: 40, FontSize: 10},
		{S: "零依赖单二进制本地运行", X: 180, Y: 676, W: 110, FontSize: 10},

		// Row 2 (Situation A: full row at Y=652 + tight right-col continuation at Y=639)
		{S: "技术架构", X: 72, Y: 652, W: 40, FontSize: 10},
		{S: "Go + SQLite FTS5 + React", X: 180, Y: 652, W: 135, FontSize: 10},
		{S: "with embedded PDFium WASM", X: 180, Y: 639, W: 145, FontSize: 10},

		// Row 3 (Situation B: right-col line 1 at Y=615, centered left-col at Y=608, right-col line 2 at Y=601)
		{S: "智能体开发、知识库构建、多租户隔离、代码生", X: 180, Y: 615, W: 210, FontSize: 10},
		{S: "核心能力", X: 72, Y: 608, W: 40, FontSize: 10},
		{S: "成", X: 180, Y: 601, W: 10, FontSize: 10},

		// Full-width body paragraph below table (Y=586, tightly below Y=601, crosses col 1 boundary -> must terminate table)
		{S: "以上汇总表完整覆盖了平台的核心架构、部署方式与业务能力边界。", X: 72, Y: 586, W: 310, FontSize: 10},

		// Large-font heading below body paragraph (Y=560)
		{S: "项目经历详情", X: 72, Y: 560, W: 90, FontSize: 14},
	}

	md := reconstructPDFPageText(glyphs)

	wantTable := strings.Join([]string{
		"| 项目维度 | 详细说明 |",
		"| --- | --- |",
		"| 部署形态 | 零依赖单二进制本地运行 |",
		"| 技术架构 | Go + SQLite FTS5 + React with embedded PDFium WASM |",
		"| 核心能力 | 智能体开发、知识库构建、多租户隔离、代码生成 |",
	}, "\n")
	if !strings.Contains(md, wantTable) {
		t.Fatalf("expected merged GFM table:\n%s\n\ngot:\n%s", wantTable, md)
	}
	if strings.Contains(md, "代码生核心能力成") {
		t.Errorf("vertically centered cell text was scrambled out of table:\n%s", md)
	}
	if !strings.Contains(md, wantTable+"\n\n以上汇总表完整覆盖了平台的核心架构、部署方式与业务能力边界。") {
		t.Errorf("expected full-width paragraph to stay outside the table:\n%s", md)
	}
	if !strings.Contains(md, "### 项目经历详情") {
		t.Errorf("expected following large-font heading to stay intact:\n%s", md)
	}

	// Also verify compact inter-row spacing (16pt <= bodyFS*1.8) before a vertically-centered row
	// still forms a brand-new Situation B row instead of being greedily appended to Row 1.
	compactGlyphs := []pdfGlyph{
		{S: "维度", X: 72, Y: 700, W: 20, FontSize: 10},
		{S: "内容", X: 160, Y: 700, W: 20, FontSize: 10},
		{S: "定位", X: 72, Y: 684, W: 20, FontSize: 10},
		{S: "轻量级知识工作台", X: 160, Y: 684, W: 80, FontSize: 10},
		// Gap from Y=684 to Y=668 is 16pt (<= 18pt), followed by centered Col 0 at Y=661 and Col 1 tail at Y=654.
		{S: "智能体开发、知识库构建、多租户隔离、代码生", X: 160, Y: 668, W: 210, FontSize: 10},
		{S: "核心能力", X: 72, Y: 661, W: 40, FontSize: 10},
		{S: "成", X: 160, Y: 654, W: 10, FontSize: 10},
	}
	compactMD := reconstructPDFPageText(compactGlyphs)
	wantCompact := strings.Join([]string{
		"| 维度 | 内容 |",
		"| --- | --- |",
		"| 定位 | 轻量级知识工作台 |",
		"| 核心能力 | 智能体开发、知识库构建、多租户隔离、代码生成 |",
	}, "\n")
	if compactMD != wantCompact {
		t.Fatalf("compact vertically-centered table mismatch:\nwant:\n%s\n\ngot:\n%s", wantCompact, compactMD)
	}
}

func TestPDFTableCenteredHeaderWithLeftAlignedDataRows(t *testing.T) {
	// Centered header ("项目" at x=140, "详情" at x=420) above left-aligned data rows
	// ("姓名" at x=40, "陆韦良" at x=300, etc.) plus a vertically-centered wrapped last row.
	// Previously the centered header missed alignTol vs x=300 and fell out of the table,
	// causing "姓名 | 陆韦良" to become the Markdown table header.
	glyphs := []pdfGlyph{
		// Row 0: centered header (Y=700)
		{S: "项目", X: 140, Y: 700, W: 20, FontSize: 10},
		{S: "详情", X: 420, Y: 700, W: 20, FontSize: 10},

		// Row 1: left-aligned first data row (Y=676)
		{S: "姓名", X: 40, Y: 676, W: 20, FontSize: 10},
		{S: "陆韦良", X: 300, Y: 676, W: 30, FontSize: 10},

		// Row 2: left-aligned second data row (Y=652)
		{S: "岗位方向", X: 40, Y: 652, W: 40, FontSize: 10},
		{S: "AI 应用与后端架构师", X: 300, Y: 652, W: 110, FontSize: 10},

		// Row 3: vertically centered left cell + 2-line wrapped right cell
		{S: "智能体开发、知识库构建、多租户隔离、代码生", X: 300, Y: 628, W: 210, FontSize: 10},
		{S: "核心能力", X: 40, Y: 621, W: 40, FontSize: 10},
		{S: "成", X: 300, Y: 614, W: 10, FontSize: 10},
	}

	md := reconstructPDFPageText(glyphs)
	want := strings.Join([]string{
		"| 项目 | 详情 |",
		"| --- | --- |",
		"| 姓名 | 陆韦良 |",
		"| 岗位方向 | AI 应用与后端架构师 |",
		"| 核心能力 | 智能体开发、知识库构建、多租户隔离、代码生成 |",
	}, "\n")

	if md != want {
		t.Fatalf("centered header table mismatch:\nwant:\n%s\n\ngot:\n%s", want, md)
	}
}

func TestPDFSectionizeCrossPageTableAndNoEmptyCoverShell(t *testing.T) {
	// 1. Cross-page table inside a semantic-headed PDF must NOT be split by "## 第 2 页",
	//    and consecutive bodyless cover/subtitle headings must NOT emit empty shell sections.
	pdfMD := strings.Join([]string{
		"## 第 1 页",
		"",
		"### 个人简历",
		"",
		"### 高级 AI 系统工程师",
		"",
		"### 个人简介",
		"",
		"专注 Go 后端与本地 AI 知识库架构设计。",
		"",
		"### 技术栈总结",
		"",
		"| 类别 | 技术栈 |",
		"| --- | --- |",
		"| 后端 | Go / SQLite FTS5 |",
		"",
		"## 第 2 页",
		"",
		"| 前端 | React / TypeScript / Tailwind |",
		"| 解析 | PDFium WASM / DOCX |",
		"",
		"### 项目经历",
		"",
		"负责 PayaBase 零依赖知识工作台核心研发。",
	}, "\n")

	secs := sectionizeMarkdown(pdfMD, defaultMaxSectionRunes)
	if len(secs) != 3 {
		t.Fatalf("expected exactly 3 substantive sections (no empty cover shells, no page-break split), got %d: %+v", len(secs), secs)
	}

	// Section 1: cover titles carried into first substantive section, no empty shell.
	if secs[0].Heading != "个人简介" {
		t.Errorf("sec[0].Heading = %q, want %q", secs[0].Heading, "个人简介")
	}
	if !strings.Contains(secs[0].Content, "个人简历") || !strings.Contains(secs[0].Content, "专注 Go 后端") {
		t.Errorf("sec[0] should retain cover titles and body:\n%s", secs[0].Content)
	}

	// Section 2: cross-page table remains intact in a single section while preserving "## 第 2 页".
	if secs[1].Heading != "技术栈总结" {
		t.Errorf("sec[1].Heading = %q, want %q", secs[1].Heading, "技术栈总结")
	}
	for _, mustContain := range []string{"| 后端 | Go / SQLite FTS5 |", "## 第 2 页", "| 前端 | React / TypeScript / Tailwind |", "| 解析 | PDFium WASM / DOCX |"} {
		if !strings.Contains(secs[1].Content, mustContain) {
			t.Errorf("sec[1] missing %q (cross-page table was cut):\n%s", mustContain, secs[1].Content)
		}
	}

	// Section 3: next semantic heading starts cleanly.
	if secs[2].Heading != "项目经历" {
		t.Errorf("sec[2].Heading = %q, want %q", secs[2].Heading, "项目经历")
	}
	for _, s := range secs {
		if strings.Contains(s.Heading, "第 1 页") || strings.Contains(s.Heading, "第 2 页") {
			t.Errorf("synthetic PDF page heading leaked into semantic outline: %q", s.Heading)
		}
	}

	// 2. Pure body multi-page PDF without any semantic headings MUST still split by "## 第 N 页".
	plainMultiPagePDF := "## 第 1 页\n\n第一页纯扫描正文内容，无大字号章节标题。\n\n## 第 2 页\n\n第二页纯扫描正文内容，继续展开论述。\n"
	pageSecs := sectionizeMarkdown(plainMultiPagePDF, defaultMaxSectionRunes)
	if len(pageSecs) != 2 {
		t.Fatalf("expected 2 page sections for headingless PDF, got %d: %+v", len(pageSecs), pageSecs)
	}
	if pageSecs[0].Heading != "第 1 页" || pageSecs[1].Heading != "第 2 页" {
		t.Errorf("expected page headings [第 1 页, 第 2 页], got [%q, %q]", pageSecs[0].Heading, pageSecs[1].Heading)
	}
}

func TestPDFLayoutPipelineAdaptiveGapKPICardAndWrappedHeading(t *testing.T) {
	// 1. Adaptive line-spacing paragraph detection (1.7x loose-leading Chinese must NOT split mid-word,
	//    mid-sentence jitter <= 1.45*typicalLineGap stays joined, real paragraph gap > 1.28*typicalLineGap splits).
	looseGlyphs := []pdfGlyph{
		{S: "系统旨在构建高可用人工智", X: 72, Y: 720, W: 140, FontSize: 10},
		{S: "能检索与推理平台，通过本", X: 72, Y: 703, W: 140, FontSize: 10}, // dy=17 (1.7x)
		{S: "地预分词实现毫秒级精确查", X: 72, Y: 686, W: 140, FontSize: 10}, // dy=17 (1.7x)
		// Slight mid-sentence jitter (dy=22.5 > 17*1.28=21.76, but <= 17*1.45=24.65 & prev lacks sentence punct)
		{S: "询与原文行号引用锚点定位。", X: 72, Y: 663.5, W: 140, FontSize: 10},
		// Genuine new paragraph after sentence-ending "。" (dy=25.5 > 21.76)
		{S: "第二段进一步阐述单二进制部署与本地数据隐私保障机制。", X: 72, Y: 638, W: 260, FontSize: 10},
		{S: "全部文档与索引均落盘在本地 SQLite 数据库中。", X: 72, Y: 621, W: 220, FontSize: 10}, // dy=17
	}
	looseMD := reconstructPDFPageText(looseGlyphs)
	wantPara1 := "系统旨在构建高可用人工智能检索与推理平台，通过本地预分词实现毫秒级精确查询与原文行号引用锚点定位。"
	wantPara2 := "第二段进一步阐述单二进制部署与本地数据隐私保障机制。全部文档与索引均落盘在本地 SQLite 数据库中。"
	if looseMD != wantPara1+"\n\n"+wantPara2 {
		t.Fatalf("adaptive line-gap paragraph split mismatch:\nwant:\n%s\n\ngot:\n%s", wantPara1+"\n\n"+wantPara2, looseMD)
	}

	// 2. Multi-column large-font KPI metric banner must NOT become a heading;
	//    instead it pairs with the aligned label row below as a 2-row GFM table.
	kpiGlyphs := []pdfGlyph{
		// Row 0: large-font (18pt) 4-column KPI metrics (Y=700)
		{S: "7", X: 72, Y: 700, W: 12, FontSize: 18},
		{S: "99.5%", X: 190, Y: 700, W: 54, FontSize: 18},
		{S: "23ms", X: 320, Y: 700, W: 48, FontSize: 18},
		{S: "P1", X: 450, Y: 700, W: 24, FontSize: 18},
		// Row 1: 9.5pt 4-column labels (Y=674, dy=26)
		{S: "核心模块", X: 62, Y: 674, W: 38, FontSize: 9.5},
		{S: "线上可用率", X: 190, Y: 674, W: 48, FontSize: 9.5},
		{S: "平均检索延迟", X: 310, Y: 674, W: 58, FontSize: 9.5},
		{S: "故障等级上限", X: 435, Y: 674, W: 58, FontSize: 9.5},
		// Body prose below KPI card
		{S: "以上核心指标统计周期覆盖近十二个月生产环境全量请求数据，系统运行持续保持平稳。", X: 62, Y: 642, W: 380, FontSize: 10},
		{S: "后续版本将进一步降低长文档异步解析的内存峰值占用并提升并发吞吐表现。", X: 62, Y: 626, W: 360, FontSize: 10},
	}
	kpiMD := reconstructPDFPageText(kpiGlyphs)
	if strings.Contains(kpiMD, "### 7") {
		t.Fatalf("multi-column KPI metric row was falsely promoted to heading:\n%s", kpiMD)
	}
	wantKPI := "| 7 | 99.5% | 23ms | P1 |\n| --- | --- | --- | --- |\n| 核心模块 | 线上可用率 | 平均检索延迟 | 故障等级上限 |"
	if !strings.Contains(kpiMD, wantKPI) {
		t.Fatalf("expected 2-row GFM table for KPI card:\nwant:\n%s\n\ngot:\n%s", wantKPI, kpiMD)
	}
	if !strings.Contains(kpiMD, wantKPI+"\n\n以上核心指标统计周期") {
		t.Errorf("body paragraph below KPI card should stay outside table:\n%s", kpiMD)
	}

	// 3. Wrapped same-font-size large cover heading merges into one ### heading,
	//    while different-size subtitle and distinct numbered chapter headings stay separate.
	headingGlyphs := []pdfGlyph{
		// Wrapped 22pt cover title (dy=30 <= 22*1.8=39.6)
		{S: "基于大模型的企业级", X: 72, Y: 740, W: 198, FontSize: 22},
		{S: "智能知识库平台架构设计", X: 72, Y: 710, W: 242, FontSize: 22},
		// Smaller 14pt subtitle (font diff > 10% -> must NOT merge into 22pt cover title)
		{S: "技术方案白皮书", X: 72, Y: 682, W: 98, FontSize: 14},
		// Body lines (10pt) to establish bodyFS = 10pt
		{S: "本文档系统梳理了企业级轻量知识库在文档解析、全文检索与可核验引用方面的核心架构方案。", X: 72, Y: 650, W: 380, FontSize: 10},
		{S: "全部组件遵循零外部依赖单二进制设计原则，支持本地化离线安全部署与快速迭代扩展。", X: 72, Y: 635, W: 380, FontSize: 10},
		{S: "下文按模块依次介绍文档解析流水线与混合索引架构的具体实现细节与性能指标约束。", X: 72, Y: 620, W: 380, FontSize: 10},
		// Two consecutive same-font chapter headings (must NOT merge because line 2 starts with "第二章")
		{S: "第一章 总体架构", X: 72, Y: 590, W: 112, FontSize: 15},
		{S: "第二章 详细设计", X: 72, Y: 568, W: 112, FontSize: 15},
		{S: "详细设计覆盖解析、存储与检索三大核心子系统。", X: 72, Y: 548, W: 220, FontSize: 10},
	}
	headingMD := reconstructPDFPageText(headingGlyphs)
	if !strings.Contains(headingMD, "### 基于大模型的企业级智能知识库平台架构设计") {
		t.Fatalf("expected wrapped 22pt cover title to merge into a single ### heading, got:\n%s", headingMD)
	}
	if strings.Contains(headingMD, "### 智能知识库平台架构设计") {
		t.Errorf("wrapped second line of cover title leaked as a separate heading:\n%s", headingMD)
	}
	if !strings.Contains(headingMD, "### 技术方案白皮书") {
		t.Errorf("expected 14pt subtitle to remain separate from 22pt cover title:\n%s", headingMD)
	}
	if !strings.Contains(headingMD, "### 第一章 总体架构\n\n### 第二章 详细设计") {
		t.Errorf("expected distinct numbered chapter headings to stay separate:\n%s", headingMD)
	}
}

func TestPDFWideFiveColumnTableNeverSplitsAsTwoColumn(t *testing.T) {
	// Construct a 5-column x 15-row wide acceptance checklist table spanning X=40..540
	// with a wide blank gutter between col 2 and col 3 around the horizontal center (~290)
	// and >=10 non-space characters on both left and right halves of every row.
	// Previously splitTwoColumnRegions mistook this for a 2-column article and sliced columns 1-2
	// away from columns 3-5; the >=3 cells/row detector must keep all 5 columns unified.
	var glyphs []pdfGlyph
	colXs := []float64{40, 110, 290, 390, 470}

	emitRow := func(y float64, cols []string) {
		for c, text := range cols {
			x := colXs[c]
			for _, r := range text {
				w := 6.0
				if r > 127 {
					w = 9.0
				}
				glyphs = append(glyphs, pdfGlyph{
					S:        string(r),
					X:        x,
					Y:        y,
					W:        w,
					FontSize: 9.5,
					TightBox: true,
				})
				x += w + 0.3
			}
		}
	}

	y := 740.0
	emitRow(y, []string{"编号", "验收检查项名称", "验收通过标准", "结果状态", "核查备注"})
	for i := 1; i <= 14; i++ {
		y -= 20
		emitRow(y, []string{
			fmt.Sprintf("CHK-%02d", i),
			fmt.Sprintf("核心模块检查项%02d", i),
			fmt.Sprintf("延迟低于%d毫秒", 20+i),
			"通过校验",
			fmt.Sprintf("已复核#%02d", i),
		})
	}

	if _, split := splitTwoColumnRegions(glyphs); split {
		t.Fatalf("splitTwoColumnRegions falsely classified 5-column x 15-row wide table as 2-column layout!")
	}

	md := reconstructPDFPageText(glyphs)
	wantHeader := "| 编号 | 验收检查项名称 | 验收通过标准 | 结果状态 | 核查备注 |\n| --- | --- | --- | --- | --- |"
	if !strings.Contains(md, wantHeader) {
		t.Fatalf("expected intact 5-column GFM Markdown table header, got:\n%s", md)
	}
	for _, wantRow := range []string{
		"| CHK-01 | 核心模块检查项01 | 延迟低于21毫秒 | 通过校验 | 已复核#01 |",
		"| CHK-14 | 核心模块检查项14 | 延迟低于34毫秒 | 通过校验 | 已复核#14 |",
	} {
		if !strings.Contains(md, wantRow) {
			t.Errorf("expected intact 5-column row %q, got:\n%s", wantRow, md)
		}
	}
}

// buildPDFWithImagesAndFonts builds a valid multi-page PDF 1.4 binary containing Helvetica (/F1),
// Courier (/F2), and embedded uncompressed DeviceRGB Image XObjects for end-to-end PDFium tests.
func buildPDFWithImagesAndFonts(pageStreams []string, images map[string]struct {
	W, H int
	RGB  [3]byte
}) []byte {
	var objs []string
	addObj := func(body string) int {
		objs = append(objs, body)
		return len(objs) // 1-based object number
	}

	// Reserve catalog (1) and pages (2) placeholders
	addObj("") // 1: Catalog
	addObj("") // 2: Pages

	f1ID := addObj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	f2ID := addObj("<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>")

	var xobjEntries []string
	for name, img := range images {
		raw := make([]byte, img.W*img.H*3)
		for p := 0; p < len(raw); p += 3 {
			raw[p] = img.RGB[0]
			raw[p+1] = img.RGB[1]
			raw[p+2] = img.RGB[2]
		}
		imgObjID := addObj(fmt.Sprintf(
			"<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length %d >>\nstream\n%s\nendstream",
			img.W, img.H, len(raw), string(raw),
		))
		xobjEntries = append(xobjEntries, fmt.Sprintf("/%s %d 0 R", name, imgObjID))
	}

	xobjDict := ""
	if len(xobjEntries) > 0 {
		xobjDict = fmt.Sprintf(" /XObject << %s >>", strings.Join(xobjEntries, " "))
	}

	var pageRefs []string
	for _, stream := range pageStreams {
		contentID := addObj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
		pageID := addObj(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >>%s >> /Contents %d 0 R >>",
			f1ID, f2ID, xobjDict, contentID,
		))
		pageRefs = append(pageRefs, fmt.Sprintf("%d 0 R", pageID))
	}

	objs[0] = "<< /Type /Catalog /Pages 2 0 R >>"
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(pageRefs, " "), len(pageRefs))

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, body := range objs {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, body)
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

func TestPDFEmbeddedImageExtractionInterleavingAndDedup(t *testing.T) {
	// Page 1:
	//   - Small repeated header logo (ImLogo: 80x80 px drawn at 90x60 pt at top Y=720..780) -> also on Page 2, must be deduped/dropped!
	//   - Text block 1 at Y=690 ("Architecture Overview")
	//   - Real diagram (ImDiag: 100x80 px drawn at 240x140 pt at Y=510..650) -> MUST be extracted & placed between blocks 1 and 2!
	//   - Tiny decorative icon (ImIcon: 16x16 px drawn at 24x24 pt at Y=470..494) -> below 48pt/64px threshold, MUST be filtered!
	//   - Text block 2 at Y=430 ("Deployment details follow below.")
	// Page 2:
	//   - Same repeated header logo (ImLogo) -> triggers cross-page small-logo dedup
	//   - Text block ("Second page summary text.")
	p1 := strings.Join([]string{
		"q 90 0 0 60 72 720 cm /ImLogo Do Q",
		"BT /F1 14 Tf 1 0 0 1 72 690 Tm (Architecture Overview) Tj ET",
		"q 240 0 0 140 72 510 cm /ImDiag Do Q",
		"q 24 0 0 24 72 470 cm /ImIcon Do Q",
		"BT /F1 10 Tf 1 0 0 1 72 430 Tm (Deployment details follow below with full storage specs.) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 414 Tm (All indexes remain local inside SQLite FTS5.) Tj ET",
	}, "\n")
	p2 := strings.Join([]string{
		"q 90 0 0 60 72 720 cm /ImLogo Do Q",
		"BT /F1 10 Tf 1 0 0 1 72 660 Tm (Second page summary text for cross-page logo dedup check.) Tj ET",
	}, "\n")

	rawPDF := buildPDFWithImagesAndFonts([]string{p1, p2}, map[string]struct {
		W, H int
		RGB  [3]byte
	}{
		"ImLogo": {W: 80, H: 80, RGB: [3]byte{30, 80, 180}},
		"ImDiag": {W: 100, H: 80, RGB: [3]byte{20, 140, 90}},
		"ImIcon": {W: 16, H: 16, RGB: [3]byte{220, 50, 50}},
	})

	doc, err := ParseWithOptions("arch-with-image.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions PDF with embedded image failed: %v", err)
	}

	if len(doc.Assets) != 1 {
		t.Fatalf("expected exactly 1 extracted diagram asset (tiny icon & repeated header logo filtered), got %d: %+v", len(doc.Assets), doc.Assets)
	}
	asset := doc.Assets[0]
	if asset.Filename != "pdf_p01_img01.png" || asset.MIMEType != "image/png" {
		t.Errorf("unexpected asset metadata: filename=%q mime=%q", asset.Filename, asset.MIMEType)
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if !bytes.HasPrefix(asset.Data, pngSig) {
		t.Errorf("extracted PDF image is not valid PNG bytes (len=%d)", len(asset.Data))
	}

	wantImgMD := "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_img01.png)"
	posOverview := strings.Index(doc.ContentMD, "Architecture Overview")
	posImg := strings.Index(doc.ContentMD, wantImgMD)
	posDeploy := strings.Index(doc.ContentMD, "Deployment details follow below")
	if posOverview < 0 || posImg < 0 || posDeploy < 0 {
		t.Fatalf("missing expected blocks in PDF markdown:\n%s", doc.ContentMD)
	}
	if !(posOverview < posImg && posImg < posDeploy) {
		t.Errorf("expected image interleaved between overview (%d) and deployment (%d), got img at %d:\n%s",
			posOverview, posDeploy, posImg, doc.ContentMD)
	}
}

func TestPDFCodeBlockMonospaceAndJSONIndentation(t *testing.T) {
	// 1. End-to-end real PDFium extraction with Courier (/F2) monospace JSON config block
	//    between Helvetica (/F1) prose paragraphs: verify FPDFText_GetFontInfo IsMono detection,
	//    ```json fence, and xStart-derived 2-space / 4-space indentation recovery.
	stream := strings.Join([]string{
		"BT /F1 10 Tf 1 0 0 1 72 740 Tm (Configuration example for local retrieval service:) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 72 718 Tm ({) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 84 704 Tm (\"mode\": \"auto\",) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 84 690 Tm (\"worker\": {) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 96 676 Tm (\"concurrency\": 2) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 84 662 Tm (}) Tj ET",
		"BT /F2 10 Tf 1 0 0 1 72 648 Tm (}) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 620 Tm (Apply changes and restart the service to take effect.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{stream}, nil)

	doc, err := Parse("config-spec.pdf", rawPDF)
	if err != nil {
		t.Fatalf("Parse monospace code PDF failed: %v", err)
	}
	wantJSON := strings.Join([]string{
		"```json",
		"{",
		`  "mode": "auto",`,
		`  "worker": {`,
		`    "concurrency": 2`,
		"  }",
		"}",
		"```",
	}, "\n")
	if !strings.Contains(doc.ContentMD, wantJSON) {
		t.Fatalf("expected indented ```json code block from real PDFium Courier glyphs:\nwant:\n%s\n\ngot:\n%s", wantJSON, doc.ContentMD)
	}

	// 2. Non-JSON monospace code snippet preserves indentation inside plain ``` fence,
	//    while a prose line with a single inline mono token stays normal prose.
	glyphs := []pdfGlyph{
		// Prose line with inline monospace filename (mono ratio < 60% -> NOT a code block)
		{S: "请检查配置文件 ", X: 72, Y: 740, W: 70, FontSize: 10, IsMono: false},
		{S: "app.go", X: 145, Y: 740, W: 36, FontSize: 10, IsMono: true},
		{S: " 中的启动参数。", X: 184, Y: 740, W: 70, FontSize: 10, IsMono: false},

		// Monospace Go code block (10pt -> monoCharW = 6pt; x=72, 84 -> 2sp, 96 -> 4sp)
		{S: "func start(port int) error {", X: 72, Y: 712, W: 168, FontSize: 10, IsMono: true},
		{S: "if port <= 0 {", X: 84, Y: 698, W: 84, FontSize: 10, IsMono: true},
		{S: "port = 8080", X: 96, Y: 684, W: 66, FontSize: 10, IsMono: true},
		{S: "}", X: 84, Y: 670, W: 6, FontSize: 10, IsMono: true},
		{S: "return serve(port)", X: 84, Y: 656, W: 108, FontSize: 10, IsMono: true},
		{S: "}", X: 72, Y: 642, W: 6, FontSize: 10, IsMono: true},

		// Trailing prose
		{S: "默认监听本地回环地址。", X: 72, Y: 612, W: 110, FontSize: 10, IsMono: false},
	}

	md := reconstructPDFPageText(glyphs)
	wantGo := strings.Join([]string{
		"```",
		"func start(port int) error {",
		"  if port <= 0 {",
		"    port = 8080",
		"  }",
		"  return serve(port)",
		"}",
		"```",
	}, "\n")
	if !strings.Contains(md, wantGo) {
		t.Fatalf("expected indented Go code fence:\nwant:\n%s\n\ngot:\n%s", wantGo, md)
	}
	if !strings.Contains(md, "请检查配置文件 app.go 中的启动参数。\n\n"+wantGo+"\n\n默认监听本地回环地址。") {
		t.Errorf("unexpected surrounding prose around code block:\n%s", md)
	}
}

func TestPDFLeftLabelCardsConsecutiveAndCrossPageLonely(t *testing.T) {
	// 1. Consecutive 01 / 02 / 03 cards (including a 4-line wrapped card 02 and a sentence-ending
	//    first right line on card 03) with tight inter-card spacing.
	page1Glyphs := []pdfGlyph{
		// Intro paragraph above cards
		{S: "系统整体流程分为四个核心阶段：", X: 72, Y: 745, W: 160, FontSize: 10},

		// Card 01 (3 lines: right title, vertically centered left "01", right desc)
		{S: "入口与身份", X: 120, Y: 716, W: 52, FontSize: 10.5},
		{S: "01", X: 72, Y: 708, W: 16, FontSize: 14},
		{S: "统一身份认证、租户边界与会话上下文。", X: 120, Y: 700, W: 185, FontSize: 10},

		// Card 02 (4 lines: right title + 2-line wrapped desc + centered left "02")
		{S: "检索引擎", X: 120, Y: 682, W: 44, FontSize: 10.5},
		{S: "基于 SQLite FTS5 与中文二元组预分词实", X: 120, Y: 668, W: 195, FontSize: 10},
		{S: "02", X: 72, Y: 661, W: 16, FontSize: 14},
		{S: "现毫秒级召回与精确行号锚点定位。", X: 120, Y: 654, W: 170, FontSize: 10},

		// Card 03 (3 lines: right line 0 already ends with "。" -> `- **03**：<joined>`)
		{S: "自动核验每一条引用来源。", X: 120, Y: 636, W: 130, FontSize: 10},
		{S: "03", X: 72, Y: 628, W: 16, FontSize: 14},
		{S: "彻底拦截大模型幻觉角标。", X: 120, Y: 620, W: 130, FontSize: 10},
	}

	page1MD := reconstructPDFPageText(page1Glyphs)
	wantPage1 := strings.Join([]string{
		"系统整体流程分为四个核心阶段：",
		"- **01 · 入口与身份**：统一身份认证、租户边界与会话上下文。",
		"- **02 · 检索引擎**：基于 SQLite FTS5 与中文二元组预分词实现毫秒级召回与精确行号锚点定位。",
		"- **03**：自动核验每一条引用来源。彻底拦截大模型幻觉角标。",
	}, "\n\n")
	if page1MD != wantPage1 {
		t.Fatalf("consecutive left-label cards mismatch:\nwant:\n%s\n\ngot:\n%s", wantPage1, page1MD)
	}

	// 2. Lonely cross-page Card 04 sitting by itself on Page 2 (pure geometry, no table header needed).
	page2Glyphs := []pdfGlyph{
		{S: "安全与隔离", X: 120, Y: 720, W: 52, FontSize: 10.5},
		{S: "04", X: 72, Y: 712, W: 16, FontSize: 14},
		{S: "本地 AES-256-GCM 密钥加密与文档删除零残留。", X: 120, Y: 704, W: 225, FontSize: 10},
	}
	page2MD := reconstructPDFPageText(page2Glyphs)
	wantPage2 := "- **04 · 安全与隔离**：本地 AES-256-GCM 密钥加密与文档删除零残留。"
	if page2MD != wantPage2 {
		t.Fatalf("lonely cross-page card mismatch:\nwant:\n%s\n\ngot:\n%s", wantPage2, page2MD)
	}
}

func TestPDFDenoisePreservesCoverHeadingMatchingRepeatedHeader(t *testing.T) {
	// Page 1 has both the small-font repeated header ("企业级智能知识库平台") and an identically
	// named large-font cover heading ("### 企业级智能知识库平台"). denoisePDFPages must strip
	// the repeated header lines on every page while preserving the promoted cover heading.
	pages := []string{
		"企业级智能知识库平台\n### 企业级智能知识库平台\n\n总体建设方案与核心架构说明。\n\n第 1 页",
		"企业级智能知识库平台\n\n### 第一章 系统架构\n\n架构设计正文。\n\n第 2 页",
		"企业级智能知识库平台\n\n### 第二章 数据治理\n\n数据治理正文。\n\n第 3 页",
	}

	cleaned := denoisePDFPages(pages)
	if !strings.HasPrefix(cleaned[0], "### 企业级智能知识库平台\n\n总体建设方案与核心架构说明。") {
		t.Fatalf("expected page 1 header stripped while keeping promoted cover heading, got:\n%s", cleaned[0])
	}
	if strings.Count(cleaned[0], "企业级智能知识库平台") != 1 {
		t.Errorf("expected exactly 1 occurrence (the cover heading) on page 1, got:\n%s", cleaned[0])
	}
	if strings.Contains(cleaned[1], "企业级智能知识库平台") || strings.Contains(cleaned[2], "企业级智能知识库平台") {
		t.Errorf("expected repeated small-font headers removed on pages 2-3, got:\np2: %s\np3: %s", cleaned[1], cleaned[2])
	}
}

func TestPDFVectorFigureClusteringAndCropping(t *testing.T) {
	// 1. Unit check on clusterVectorBoxes + filterVectorFigureClusters:
	//    - Connected colored architecture boxes + small arrowheads (distance <= 16pt) merge into 1 candidate figure.
	//    - Plain wireframe grid (no curves, fills, or small shapes) is rejected.
	//    - Cluster overlapping a recognized GFM data table is excluded.
	boxes := []pdfVectorBox{
		// Architecture diagram cluster: X=80..360 (280pt), Y=500..640 (140pt), 7 paths with fills & small arrowheads
		{Left: 80, Bottom: 590, Right: 160, Top: 640, HasNonWhiteFill: true},
		{Left: 165, Bottom: 608, Right: 182, Top: 622, IsSmallShape: true, HasNonWhiteFill: true},
		{Left: 188, Bottom: 590, Right: 268, Top: 640, HasCurve: true, HasNonWhiteFill: true},
		{Left: 274, Bottom: 608, Right: 290, Top: 622, IsSmallShape: true, HasNonWhiteFill: true},
		{Left: 296, Bottom: 590, Right: 360, Top: 640, HasNonWhiteFill: true},
		{Left: 160, Bottom: 500, Right: 280, Top: 576, HasCurve: true, HasNonWhiteFill: true},
		{Left: 214, Bottom: 577, Right: 226, Top: 589, IsSmallShape: true},

		// Plain wireframe grid below (X=80..400, Y=300..420, 6 stroked rects with zero fills/curves/small shapes -> rejected)
		{Left: 80, Bottom: 380, Right: 240, Top: 420},
		{Left: 240, Bottom: 380, Right: 400, Top: 420},
		{Left: 80, Bottom: 340, Right: 240, Top: 380},
		{Left: 240, Bottom: 340, Right: 400, Top: 380},
		{Left: 80, Bottom: 300, Right: 240, Top: 340},
		{Left: 240, Bottom: 300, Right: 400, Top: 340},

		// Shaded table cluster (X=80..400, Y=120..240, overlaps recognized GFM table -> rejected)
		{Left: 80, Bottom: 200, Right: 400, Top: 240, HasNonWhiteFill: true},
		{Left: 80, Bottom: 180, Right: 400, Top: 200, HasNonWhiteFill: true},
		{Left: 80, Bottom: 160, Right: 400, Top: 180, HasNonWhiteFill: true},
		{Left: 80, Bottom: 140, Right: 400, Top: 160, HasNonWhiteFill: true},
		{Left: 80, Bottom: 120, Right: 400, Top: 140, HasNonWhiteFill: true},
		{Left: 80, Bottom: 120, Right: 180, Top: 240, HasNonWhiteFill: true},
	}

	clusters := clusterVectorBoxes(boxes, vectorClusterGapPt)
	if len(clusters) != 3 {
		t.Fatalf("expected 3 separate clusters, got %d: %+v", len(clusters), clusters)
	}
	tableRects := []pdfRect{{Left: 70, Bottom: 110, Right: 410, Top: 250}}
	kept := filterVectorFigureClusters(clusters, nil, tableRects, 612, 792)
	if len(kept) != 1 {
		t.Fatalf("expected exactly 1 kept architecture diagram cluster (wireframe & GFM table excluded), got %d: %+v", len(kept), kept)
	}
	if kept[0].Count != 7 || kept[0].Right-kept[0].Left < 270 || kept[0].Top-kept[0].Bottom < 130 {
		t.Errorf("unexpected kept cluster bounds: %+v", kept[0])
	}

	// 2. End-to-end real PDFium vector diagram cropping:
	//    - Heading at Y=720 ("System Architecture")
	//    - Single 0.8pt thin horizontal rule at Y=700 (must be ignored!)
	//    - 7 filled colored rectangles + curved arrow forming a 340pt x 140pt diagram at Y=510..650
	//    - Trailing body paragraph at Y=440 ("Storage engine details below.")
	vecStream := strings.Join([]string{
		"BT /F1 14 Tf 1 0 0 1 72 720 Tm (System Architecture) Tj ET",
		// Thin 0.8pt separator line -> filtered out (< 2pt)
		"0.7 0.7 0.7 rg 72 700 460 0.8 re f",
		// Vector architecture diagram (7 paths within 16pt spacing, X=80..420, Y=510..650)
		"0.2 0.4 0.8 rg 80 600 90 45 re f",
		"0.1 0.2 0.5 rg 174 618 14 10 re f",
		"0.2 0.6 0.5 rg 192 600 100 45 re f",
		"0.1 0.2 0.5 rg 296 618 14 10 re f",
		"0.6 0.3 0.7 rg 314 600 106 45 re f",
		"0.1 0.2 0.5 rg 236 584 12 14 re f",
		"0.9 0.6 0.2 rg 160 510 180 70 re f",
		// Trailing body text
		"0 0 0 rg",
		"BT /F1 10 Tf 1 0 0 1 72 440 Tm (Storage engine details below with SQLite FTS5 indexing.) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 424 Tm (All documents stay local on disk.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{vecStream}, nil)

	doc, err := ParseWithOptions("vector-arch.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions vector PDF failed: %v", err)
	}
	if len(doc.Assets) != 1 {
		t.Fatalf("expected 1 cropped vector figure PNG asset, got %d: %+v", len(doc.Assets), doc.Assets)
	}
	if doc.Assets[0].Filename != "pdf_p01_fig01.png" || doc.Assets[0].MIMEType != "image/png" {
		t.Errorf("unexpected vector figure metadata: %+v", doc.Assets[0])
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if !bytes.HasPrefix(doc.Assets[0].Data, pngSig) {
		t.Errorf("cropped vector figure is not a valid PNG")
	}

	wantImg := "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_fig01.png)"
	posHead := strings.Index(doc.ContentMD, "System Architecture")
	posFig := strings.Index(doc.ContentMD, wantImg)
	posTail := strings.Index(doc.ContentMD, "Storage engine details below")
	if posHead < 0 || posFig < 0 || posTail < 0 || !(posHead < posFig && posFig < posTail) {
		t.Fatalf("expected vector figure interleaved between heading and trailing prose, got:\n%s", doc.ContentMD)
	}
}

func TestPDFVLMImageEnrichmentAndSilentDegradation(t *testing.T) {
	// Build a minimal real PDF containing 1 embedded 100x80 diagram + surrounding text.
	stream := strings.Join([]string{
		"BT /F1 14 Tf 1 0 0 1 72 720 Tm (Platform Overview) Tj ET",
		"q 240 0 0 140 72 520 cm /ImArch Do Q",
		"BT /F1 10 Tf 1 0 0 1 72 440 Tm (Implementation notes follow below.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{stream}, map[string]struct {
		W, H int
		RGB  [3]byte
	}{
		"ImArch": {W: 100, H: 80, RGB: [3]byte{30, 120, 210}},
	})

	// 1. With configured VisionBaseURL + VisionModel: caption is appended directly below ![...](...)
	//    and becomes searchable in parsed sections.
	var vlmCalls int
	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vlmCalls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "系统总体架构图，自上而下展示网关层、智能体编排层与 SQLite FTS5 本地存储层的调用流向。",
					},
				},
			},
		})
	}))
	defer mockVLM.Close()

	var progressStages []string
	doc, err := ParseWithOptions("enriched.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser: PDFParserConfig{
			Mode:          PDFModeAuto,
			VisionBaseURL: mockVLM.URL,
			VisionModel:   "mock-vl",
		},
		OnProgress: func(done, total int, stage string) {
			progressStages = append(progressStages, stage)
		},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions with VLM image enrichment failed: %v", err)
	}
	if vlmCalls != 1 {
		t.Errorf("expected 1 VLM caption call, got %d", vlmCalls)
	}
	wantBlock := "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_img01.png)\n> **图示解析**：系统总体架构图，自上而下展示网关层、智能体编排层与 SQLite FTS5 本地存储层的调用流向。"
	if !strings.Contains(doc.ContentMD, wantBlock) {
		t.Fatalf("expected VLM caption blockquote right below image line:\nwant:\n%s\n\ngot:\n%s", wantBlock, doc.ContentMD)
	}
	sawProgress := false
	for _, st := range progressStages {
		if strings.Contains(st, "正在理解第 1/1 张图示") {
			sawProgress = true
			break
		}
	}
	if !sawProgress {
		t.Errorf("expected progress report '正在理解第 1/1 张图示', got %v", progressStages)
	}

	// 2. Without VisionBaseURL/VisionModel: silently skips VLM enrichment with zero failure.
	docNoVLM, err := ParseWithOptions("plain.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions without vision model failed: %v", err)
	}
	if strings.Contains(docNoVLM.ContentMD, "图示解析") {
		t.Errorf("expected no caption when vision model is unconfigured, got:\n%s", docNoVLM.ContentMD)
	}
	if !strings.Contains(docNoVLM.ContentMD, "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_img01.png)") {
		t.Errorf("expected image preserved when vision model is unconfigured:\n%s", docNoVLM.ContentMD)
	}

	// 3. When VLM endpoint errors (HTTP 500): silently skips failed image caption without failing parse.
	failingVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "vision upstream error", http.StatusInternalServerError)
	}))
	defer failingVLM.Close()

	docFailVLM, err := ParseWithOptions("fail-vlm.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser: PDFParserConfig{
			Mode:          PDFModeAuto,
			VisionBaseURL: failingVLM.URL,
			VisionModel:   "mock-vl",
		},
	})
	if err != nil {
		t.Fatalf("expected parse to succeed when VLM captioning fails, got err=%v", err)
	}
	if strings.Contains(docFailVLM.ContentMD, "图示解析") {
		t.Errorf("expected failed VLM caption silently skipped, got:\n%s", docFailVLM.ContentMD)
	}
	if len(docFailVLM.Assets) != 1 {
		t.Errorf("expected extracted asset preserved on VLM failure, got %d", len(docFailVLM.Assets))
	}
}

func TestBuildPDFiumFontFSConfig(t *testing.T) {
	// Embedded WenQuanYi Micro Hei fallback font must always be bundled so buildPDFiumFontFSConfig never returns nil.
	data, err := embeddedCJKFonts.ReadFile("fonts/wqy-microhei.ttc")
	if err != nil || len(data) < 1024*1024 {
		t.Fatalf("expected embedded wqy-microhei.ttc font, err=%v len=%d", err, len(data))
	}
	if fsCfg := buildPDFiumFontFSConfig(); fsCfg == nil {
		t.Fatalf("expected buildPDFiumFontFSConfig() to return non-nil FSConfig with embedded CJK font")
	}
	if fsCfg := buildPDFiumFontFSConfigWithHost(false); fsCfg == nil {
		t.Fatalf("expected embedded-only buildPDFiumFontFSConfigWithHost(false) to return non-nil FSConfig")
	}
}

func TestPDFVectorFigureTextDedupFallbackAndPerPageProgress(t *testing.T) {
	// Page 1: Heading (Y=720) -> 7-path colored vector diagram (X=80..420, Y=510..650)
	// with labels drawn INSIDE the diagram boxes -> trailing body prose (Y=440).
	page1Stream := strings.Join([]string{
		"BT /F1 14 Tf 1 0 0 1 72 720 Tm (Architecture Overview) Tj ET",
		// Colored architecture boxes + connector arrows (7 paths)
		"0.2 0.4 0.8 rg 80 600 90 45 re f",
		"0.1 0.2 0.5 rg 174 618 14 10 re f",
		"0.2 0.6 0.5 rg 192 600 100 45 re f",
		"0.1 0.2 0.5 rg 296 618 14 10 re f",
		"0.6 0.3 0.7 rg 314 600 106 45 re f",
		"0.1 0.2 0.5 rg 236 584 12 14 re f",
		"0.9 0.6 0.2 rg 160 510 180 70 re f",
		// Labels strictly inside the vector diagram bounds [80..420, 510..650]
		"1 1 1 rg",
		"BT /F1 10 Tf 1 0 0 1 92 618 Tm (API Gateway) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 206 618 Tm (Agent Core) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 196 542 Tm (SQLite FTS5) Tj ET",
		// Body prose outside the diagram
		"0 0 0 rg",
		"BT /F1 10 Tf 1 0 0 1 72 440 Tm (Storage engine details below with local indexing.) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 72 424 Tm (All documents stay private on disk.) Tj ET",
	}, "\n")
	page2Stream := strings.Join([]string{
		"BT /F1 10 Tf 1 0 0 1 72 720 Tm (Second page operational summary paragraph.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{page1Stream, page2Stream}, nil)

	// 1. Without VLM: diagram labels must NOT leak into prose above/below image,
	//    and must be emitted cleanly once as `> **图内文字**：...`.
	var builtinStages []string
	docNoVLM, err := ParseWithOptions("vec-dedup.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
		OnProgress: func(done, total int, stage string) {
			builtinStages = append(builtinStages, stage)
		},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions without VLM failed: %v", err)
	}
	if len(docNoVLM.Assets) != 1 || docNoVLM.Assets[0].Filename != "pdf_p01_fig01.png" {
		t.Fatalf("expected 1 cropped vector figure asset, got %+v", docNoVLM.Assets)
	}
	for _, label := range []string{"API Gateway", "Agent Core", "SQLite FTS5"} {
		if !strings.Contains(docNoVLM.Assets[0].FallbackText, label) {
			t.Errorf("expected FallbackText to contain %q, got %q", label, docNoVLM.Assets[0].FallbackText)
		}
		if cnt := strings.Count(docNoVLM.ContentMD, label); cnt != 1 {
			t.Errorf("expected %q to appear exactly once (only inside fallback blockquote, no prose leak), got %d in:\n%s", label, cnt, docNoVLM.ContentMD)
		}
	}
	wantImgLine := "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_fig01.png)\n> **图内文字**："
	if !strings.Contains(docNoVLM.ContentMD, wantImgLine) {
		t.Fatalf("expected fallback text blockquote directly below vector image:\n%s", docNoVLM.ContentMD)
	}
	if !strings.Contains(docNoVLM.ContentMD, "Storage engine details below with local indexing.") {
		t.Errorf("expected surrounding body prose preserved, got:\n%s", docNoVLM.ContentMD)
	}
	var sawP1, sawP2 bool
	for _, st := range builtinStages {
		if st == "正在解析第 1/2 页" {
			sawP1 = true
		}
		if st == "正在解析第 2/2 页" {
			sawP2 = true
		}
	}
	if !sawP1 || !sawP2 {
		t.Errorf("expected per-page progress reports 1/2 and 2/2, got %v", builtinStages)
	}

	// 2. With VLM returning a semantic caption: emit `> **图示解析**：...` and omit `> **图内文字**：`.
	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "系统架构图：请求经网关进入智能体核心并落盘本地索引。"}},
			},
		})
	}))
	defer mockVLM.Close()

	var vlmStages []string
	docVLM, err := ParseWithOptions("vec-vlm.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser: PDFParserConfig{
			Mode:          PDFModeAuto,
			VisionBaseURL: mockVLM.URL,
			VisionModel:   "mock-vl",
		},
		OnProgress: func(done, total int, stage string) {
			vlmStages = append(vlmStages, stage)
		},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions with VLM failed: %v", err)
	}
	wantCaption := "![第 1 页插图](/api/kbs/kb1/docs/doc1/assets/pdf_p01_fig01.png)\n> **图示解析**：系统架构图：请求经网关进入智能体核心并落盘本地索引。"
	if !strings.Contains(docVLM.ContentMD, wantCaption) {
		t.Fatalf("expected VLM caption below vector figure, got:\n%s", docVLM.ContentMD)
	}
	if strings.Contains(docVLM.ContentMD, "图内文字") {
		t.Errorf("expected VLM caption to take precedence over fallback text, got:\n%s", docVLM.ContentMD)
	}
	if strings.Contains(docVLM.ContentMD, "API Gateway") {
		t.Errorf("expected diagram-internal label suppressed from body prose when VLM caption succeeds, got:\n%s", docVLM.ContentMD)
	}
	idxPage2, idxCap := -1, -1
	for idx, st := range vlmStages {
		if st == "正在解析第 2/2 页" && idxPage2 < 0 {
			idxPage2 = idx
		}
		if st == "正在理解第 1/1 张图示" && idxCap < 0 {
			idxCap = idx
		}
	}
	if idxPage2 < 0 || idxCap < 0 || idxPage2 >= idxCap {
		t.Errorf("expected page parse progress before VLM caption progress, got %v", vlmStages)
	}
}

func countDarkPixelsInRect(img image.Image, x0, y0, x1, y1 int) int {
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	dark := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r < 0xd000 && g < 0xd000 && bl < 0xd000 {
				dark++
			}
		}
	}
	return dark
}

func TestPDFUnembeddedSTSongRendersCJKPixels(t *testing.T) {
	// Minimal valid PDF (612x792 pt) using unembedded Adobe-GB1 STSong-Light (UniGB-UCS2-H)
	// drawing "中文测试架构图" (UTF-16BE: 4E2D 6587 6D4B 8BD5 67B6 6784 56FE) at (72, 680) 36pt.
	stream := "0 0 0 rg\nBT /F0 36 Tf 1 0 0 1 72 680 Tm <4E2D65876D4B8BD567B6678456FE> Tj ET"
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F0 5 0 R >> >> /Contents 4 0 R >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(stream), stream),
		"5 0 obj\n<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [6 0 R] >>\nendobj\n",
		"6 0 obj\n<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 2 >> /FontDescriptor 7 0 R /DW 1000 >>\nendobj\n",
		"7 0 obj\n<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [-250 -143 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 737 /StemV 80 >>\nendobj\n",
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
	pdfBytes := buf.Bytes()

	// At 150 DPI on a 612x792pt page (1275x1650 px), text at x=[72..340]pt, y=[665..730]pt
	// maps to pixel box x=[130..750], y=[110..280].
	assertCJKRegionNonBlank := func(t *testing.T, img image.Image) {
		t.Helper()
		dark := countDarkPixelsInRect(img, 130, 110, 750, 280)
		if dark < 800 {
			t.Fatalf("expected unembedded STSong-Light CJK text region to contain rendered dark glyph pixels (>=800), got %d (blank CJK render)", dark)
		}
	}

	t.Run("default_pool_embedded_plus_host", func(t *testing.T) {
		pngs, total, err := renderPDFPagesWithPDFium(context.Background(), pdfBytes, 1)
		if err != nil || total != 1 || len(pngs) != 1 {
			t.Fatalf("renderPDFPagesWithPDFium STSong failed: total=%d len=%d err=%v", total, len(pngs), err)
		}
		img, err := png.Decode(bytes.NewReader(pngs[0]))
		if err != nil {
			t.Fatalf("png.Decode failed: %v", err)
		}
		assertCJKRegionNonBlank(t, img)
	})

	t.Run("embedded_cjk_only_no_host_fonts", func(t *testing.T) {
		pool, err := webassembly.Init(webassembly.Config{
			MinIdle:      0,
			MaxIdle:      1,
			MaxTotal:     1,
			ReuseWorkers: true,
			FSConfig:     buildPDFiumFontFSConfigWithHost(false),
			Stdout:       io.Discard,
			Stderr:       io.Discard,
		})
		if err != nil {
			t.Fatalf("webassembly.Init embedded-only failed: %v", err)
		}
		defer func() { _ = pool.Close() }()

		inst, err := pool.GetInstance(30 * time.Second)
		if err != nil {
			t.Fatalf("GetInstance failed: %v", err)
		}
		defer func() { _ = inst.Close() }()

		doc, err := inst.OpenDocument(&requests.OpenDocument{File: &pdfBytes})
		if err != nil {
			t.Fatalf("OpenDocument failed: %v", err)
		}
		defer func() {
			_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
		}()

		rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
			Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: 0}},
			DPI:  150,
		})
		if err != nil {
			t.Fatalf("RenderPageInDPI failed: %v", err)
		}
		defer rendered.Cleanup()

		opaque := ensureOpaqueWhiteImage(rendered.Result.RenderedImage, rendered.Result.HasTransparency)
		assertCJKRegionNonBlank(t, opaque)
	})
}

func TestPDFPieChartFiveSectorsAndOuterShortLabels(t *testing.T) {
	// 1. Unit check: 3-bar colored chart (120x90pt, Count=3, FilledShapeCount=3) and
	//    5-sector curved pie chart (140x140pt, Count=5, CurveCount=5) pass relaxed rich-chart gate,
	//    while plain stroked 4-path box stays rejected under strict >=6 & >=180x90pt gate.
	pieAndBar := []pdfVectorCluster{
		{Left: 200, Bottom: 220, Right: 340, Top: 360, Count: 5, CurveCount: 5, FilledShapeCount: 5},
		{Left: 60, Bottom: 220, Right: 180, Top: 310, Count: 3, FilledShapeCount: 3},
		{Left: 400, Bottom: 220, Right: 530, Top: 310, Count: 4, SmallShapeCount: 1}, // plain non-rich -> rejected
	}
	kept := filterVectorFigureClusters(pieAndBar, nil, nil, 612, 792)
	if len(kept) != 2 {
		t.Fatalf("expected 2 rich chart clusters kept (5-sector pie + 3-bar chart) and plain 4-path cluster rejected, got %d: %+v", len(kept), kept)
	}

	// 2. End-to-end PDFium test: 5-sector Bezier pie chart (center 280,300, radius ~75pt -> ~150x150pt,
	//    only 5 vector paths total!) surrounded by 5 outer short labels (External, Docs, API, Collab, DB)
	//    within 40pt, plus an unrelated heading above and body prose below.
	//    Assert:
	//    - Pie chart is cropped as pdf_p01_fig01.png despite having only 5 paths & ~150x150pt size.
	//    - All 5 outer labels are absorbed into the crop bounds (so none leak as stray body lines like
	//      "Docs API / Collab / DB") and are preserved in FallbackText for FTS5.
	//    - Unrelated heading & body sentence remain intact in Markdown prose.
	pieStream := strings.Join([]string{
		"0 0 0 rg",
		"BT /F1 14 Tf 1 0 0 1 72 520 Tm (Data Source Distribution) Tj ET",
		// 5 curved filled Bezier pie sectors around (280, 300) with radius ~75pt (X=205..355, Y=225..375)
		"0.04 0.39 0.81 rg 280 300 m 280 375 l 322 375 355 342 355 300 c 280 300 l f",
		"0.21 0.70 0.49 rg 280 300 m 355 300 l 355 258 322 225 280 225 c 280 300 l f",
		"0.40 0.33 0.75 rg 280 300 m 280 225 l 242 225 212 250 206 286 c 280 300 l f",
		"1.00 0.60 0.12 rg 280 300 m 206 286 l 203 318 218 349 245 366 c 280 300 l f",
		"0.87 0.21 0.04 rg 280 300 m 245 366 l 256 372 268 375 280 375 c 280 300 l f",
		// 5 outer short labels sitting 12~22pt outside the pie sectors
		"0 0 0 rg",
		"BT /F1 10 Tf 1 0 0 1 255 390 Tm (External) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 364 338 Tm (Docs) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 178 338 Tm (API) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 170 250 Tm (Collab) Tj ET",
		"BT /F1 10 Tf 1 0 0 1 315 208 Tm (DB) Tj ET",
		// Unrelated prose sentence well below the pie chart
		"BT /F1 10 Tf 1 0 0 1 72 130 Tm (All five source connectors feed into the unified index pipeline.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{pieStream}, nil)

	doc, err := ParseWithOptions("pie-sources.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions pie PDF failed: %v", err)
	}
	if len(doc.Assets) != 1 || doc.Assets[0].Filename != "pdf_p01_fig01.png" {
		t.Fatalf("expected 1 cropped pie chart PNG asset, got %+v", doc.Assets)
	}
	img, err := png.Decode(bytes.NewReader(doc.Assets[0].Data))
	if err != nil {
		t.Fatalf("png.Decode cropped pie failed: %v", err)
	}
	// At 150 DPI, expanded width spans from API/Collab (~170pt) to Docs (~388pt) => ~218pt => >= 440px,
	// expanded height spans from DB (~205pt) to External (~400pt) => ~195pt => >= 390px.
	if img.Bounds().Dx() < 420 || img.Bounds().Dy() < 370 {
		t.Errorf("expected cropped pie PNG bounds expanded to include outer labels (>=420x370px), got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}

	// All 5 outer labels must be captured in FallbackText and must NOT leak as stray body lines outside `> **图内文字**：`.
	for _, lbl := range []string{"External", "Docs", "API", "Collab", "DB"} {
		if !strings.Contains(doc.Assets[0].FallbackText, lbl) {
			t.Errorf("expected FallbackText to contain outer pie label %q, got %q", lbl, doc.Assets[0].FallbackText)
		}
		if cnt := strings.Count(doc.ContentMD, lbl); cnt != 1 {
			t.Errorf("expected outer label %q to appear exactly once (only inside fallback blockquote, no stray prose lines), got %d in:\n%s", lbl, cnt, doc.ContentMD)
		}
	}
	if !strings.Contains(doc.ContentMD, "Data Source Distribution") {
		t.Errorf("expected heading preserved outside pie figure:\n%s", doc.ContentMD)
	}
	if !strings.Contains(doc.ContentMD, "All five source connectors feed into the unified index pipeline.") {
		t.Errorf("expected trailing prose preserved outside pie figure:\n%s", doc.ContentMD)
	}
}

func TestPDFLineChartAbsorbsYAndMultiColXAxisTicks(t *testing.T) {
	// End-to-end PDFium test: dual-series line chart (plot box X=120..440, Y=300..440)
	// with:
	// - Left Y-axis ticks 0..5 at X=98 (22pt left of plot Left=120)
	// - Bottom 6-column X-axis ticks (100, 300, 500, 800, 1000, 1200) at Y=282 (18pt below plot Bottom=300)
	// - Unrelated heading above at Y=540 and body prose below at Y=210.
	// Assert:
	// - Line chart is cropped into pdf_p01_fig01.png with expanded bounds covering both
	//   left Y-axis ticks and all 6 bottom X-axis ticks.
	// - None of the axis ticks (0..5 or 100..1200) leak into body prose above or below the image;
	//   they appear only once inside `> **图内文字**：...`.
	lineChartStream := strings.Join([]string{
		"0 0 0 rg",
		"BT /F1 14 Tf 1 0 0 1 72 540 Tm (Latency Trend Under Load) Tj ET",
		// Plot frame + two series curves + small point markers (X=120..440, Y=300..440)
		"0.82 0.85 0.90 RG 1 w 120 300 320 140 re S",
		// Series 1 (orange polyline + 4 square markers)
		"0.95 0.55 0.15 RG 2 w 130 420 m 230 395 l 330 370 l 430 355 l S",
		"0.95 0.55 0.15 rg 127 417 6 6 re f",
		"0.95 0.55 0.15 rg 227 392 6 6 re f",
		"0.95 0.55 0.15 rg 327 367 6 6 re f",
		"0.95 0.55 0.15 rg 427 352 6 6 re f",
		// Series 2 (blue polyline + 4 square markers)
		"0.12 0.45 0.85 RG 2 w 130 380 m 230 360 l 330 342 l 430 330 l S",
		"0.12 0.45 0.85 rg 127 377 6 6 re f",
		"0.12 0.45 0.85 rg 227 357 6 6 re f",
		"0.12 0.45 0.85 rg 327 339 6 6 re f",
		"0.12 0.45 0.85 rg 427 327 6 6 re f",
		// Left Y-axis ticks (5, 4, 3, 2, 1, 0) at X=102 (~18pt left of plot box)
		"0 0 0 rg",
		"BT /F1 9 Tf 1 0 0 1 102 436 Tm (5) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 102 408 Tm (4) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 102 380 Tm (3) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 102 352 Tm (2) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 102 324 Tm (1) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 102 298 Tm (0) Tj ET",
		// Bottom multi-column X-axis ticks (6 cells on Y=282, 18pt below plot box)
		"BT /F1 9 Tf 1 0 0 1 124 282 Tm (100) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 182 282 Tm (300) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 242 282 Tm (500) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 302 282 Tm (800) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 360 282 Tm (1000) Tj ET",
		"BT /F1 9 Tf 1 0 0 1 420 282 Tm (1200) Tj ET",
		// Unrelated prose below the chart
		"BT /F1 10 Tf 1 0 0 1 72 210 Tm (Throughput scales smoothly while tail latency stays bounded.) Tj ET",
	}, "\n")
	rawPDF := buildPDFWithImagesAndFonts([]string{lineChartStream}, nil)

	doc, err := ParseWithOptions("line-chart.pdf", rawPDF, ParseOptions{
		AssetURLPrefix: "/api/kbs/kb1/docs/doc1/assets",
		PDFParser:      PDFParserConfig{Mode: PDFModeBuiltin},
	})
	if err != nil {
		t.Fatalf("ParseWithOptions line chart PDF failed: %v", err)
	}
	if len(doc.Assets) != 1 || doc.Assets[0].Filename != "pdf_p01_fig01.png" {
		t.Fatalf("expected 1 cropped line chart PNG asset, got %+v", doc.Assets)
	}
	img, err := png.Decode(bytes.NewReader(doc.Assets[0].Data))
	if err != nil {
		t.Fatalf("png.Decode line chart PNG failed: %v", err)
	}
	// Original plot box was 320x140pt (667x292px at 150 DPI).
	// Expanded with left Y-axis ticks (~18pt) and bottom X-axis ticks (~22pt) + 12pt crop pad => >= 720x350px.
	if img.Bounds().Dx() < 710 || img.Bounds().Dy() < 340 {
		t.Errorf("expected cropped line chart PNG expanded to include Y & X axis ticks (>=710x340px), got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}

	// Verify none of the X/Y axis ticks leaked into prose lines outside the `> **图内文字**：` blockquote.
	for _, line := range strings.Split(doc.ContentMD, "\n") {
		tr := strings.TrimSpace(line)
		if tr == "" || strings.HasPrefix(tr, "> **图内文字**：") || strings.HasPrefix(tr, "![") || strings.HasPrefix(tr, "#") {
			continue
		}
		if tr == "Throughput scales smoothly while tail latency stays bounded." {
			continue
		}
		t.Errorf("unexpected stray axis tick or chart text leaked into body prose: %q\nfull markdown:\n%s", tr, doc.ContentMD)
	}
	for _, tick := range []string{"100", "300", "500", "800", "1000", "1200"} {
		if !strings.Contains(doc.Assets[0].FallbackText, tick) {
			t.Errorf("expected FallbackText to preserve X-axis tick %q, got %q", tick, doc.Assets[0].FallbackText)
		}
	}
	if !strings.Contains(doc.ContentMD, "Latency Trend Under Load") ||
		!strings.Contains(doc.ContentMD, "Throughput scales smoothly while tail latency stays bounded.") {
		t.Errorf("expected surrounding heading and body prose preserved:\n%s", doc.ContentMD)
	}
}
