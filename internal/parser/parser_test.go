package parser

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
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
