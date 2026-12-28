package parser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// extractDocxMarkdown parses a .docx archive using pure Go stdlib, preserving
// Heading1..6 styles as Markdown headings and Word tables as GFM Markdown tables.
func extractDocxMarkdown(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("DOCX 文件解析失败（无效 zip 容器）: %w", err)
	}

	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("DOCX 缺少 word/document.xml")
	}

	rc, err := docFile.Open()
	if err != nil {
		return "", fmt.Errorf("读取 word/document.xml 失败: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var blocks []string

	// Walk to <w:body>, then parse top-level <w:p> and <w:tbl> elements in order.
	inBody := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析 DOCX XML 失败: %w", err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			if !inBody {
				if el.Name.Local == "body" {
					inBody = true
				}
				continue
			}
			switch el.Name.Local {
			case "p":
				md, err := parseDocxParagraph(dec)
				if err != nil {
					return "", err
				}
				if md != "" {
					blocks = append(blocks, md)
				}
			case "tbl":
				md, err := parseDocxTable(dec)
				if err != nil {
					return "", err
				}
				if md != "" {
					blocks = append(blocks, md)
				}
			default:
				if err := dec.Skip(); err != nil {
					return "", err
				}
			}
		case xml.EndElement:
			if inBody && el.Name.Local == "body" {
				inBody = false
			}
		}
	}

	return normalizeText(strings.Join(blocks, "\n\n")), nil
}

func parseDocxParagraph(dec *xml.Decoder) (string, error) {
	var textBuf strings.Builder
	headingLevel := 0
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch el.Name.Local {
			case "pStyle":
				for _, attr := range el.Attr {
					if attr.Name.Local == "val" {
						if lvl := detectHeadingLevel(attr.Value); lvl > 0 {
							headingLevel = lvl
						}
					}
				}
			case "outlineLvl":
				for _, attr := range el.Attr {
					if attr.Name.Local == "val" {
						if n, err := strconv.Atoi(attr.Value); err == nil && n >= 0 && n <= 5 && headingLevel == 0 {
							headingLevel = n + 1
						}
					}
				}
			case "t":
				var chunk string
				if err := dec.DecodeElement(&chunk, &el); err != nil {
					return "", err
				}
				depth--
				textBuf.WriteString(chunk)
			case "tab":
				textBuf.WriteString(" ")
			case "br", "cr":
				textBuf.WriteString("\n")
			}
		case xml.EndElement:
			depth--
		}
	}

	text := strings.TrimSpace(textBuf.String())
	if text == "" {
		return "", nil
	}
	if headingLevel >= 1 && headingLevel <= 6 {
		// Collapse newlines inside headings.
		title := strings.Join(strings.Fields(text), " ")
		return strings.Repeat("#", headingLevel) + " " + title, nil
	}
	return text, nil
}

func parseDocxTable(dec *xml.Decoder) (string, error) {
	var rows [][]string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if el.Name.Local == "tr" {
				row, err := parseDocxTableRow(dec)
				if err != nil {
					return "", err
				}
				depth--
				if len(row) > 0 {
					rows = append(rows, row)
				}
			}
		case xml.EndElement:
			depth--
		}
	}

	if len(rows) == 0 {
		return "", nil
	}

	colCount := 0
	for _, r := range rows {
		if len(r) > colCount {
			colCount = len(r)
		}
	}
	if colCount == 0 {
		return "", nil
	}

	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteString("|")
		for i := 0; i < colCount; i++ {
			cell := ""
			if i < len(cells) {
				cell = sanitizeTableCell(cells[i])
			}
			b.WriteString(" ")
			b.WriteString(cell)
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}

	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < colCount; i++ {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func parseDocxTableRow(dec *xml.Decoder) ([]string, error) {
	var cells []string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if el.Name.Local == "tc" {
				cell, err := parseDocxTableCell(dec)
				if err != nil {
					return nil, err
				}
				depth--
				cells = append(cells, cell)
			}
		case xml.EndElement:
			depth--
		}
	}
	return cells, nil
}

func parseDocxTableCell(dec *xml.Decoder) (string, error) {
	var paras []string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if el.Name.Local == "p" {
				p, err := parseDocxParagraph(dec)
				if err != nil {
					return "", err
				}
				depth--
				// Strip heading hashes inside table cells.
				p = strings.TrimLeft(p, "# ")
				if p != "" {
					paras = append(paras, p)
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return strings.Join(paras, " "), nil
}

func sanitizeTableCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func detectHeadingLevel(styleVal string) int {
	s := strings.ToLower(strings.TrimSpace(styleVal))
	// Common English & Chinese Word heading style IDs:
	// "Heading1".."Heading6", "heading 1", "1".."6", "标题 1".."标题 6"
	for _, prefix := range []string{"heading", "标题"} {
		if strings.HasPrefix(s, prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			if n, err := strconv.Atoi(rest); err == nil && n >= 1 && n <= 6 {
				return n
			}
		}
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '6' {
		return int(s[0] - '0')
	}
	return 0
}
