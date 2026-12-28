package parser

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/dslipak/pdf"
)

// extractPDFMarkdown extracts text page-by-page from a PDF using pure Go,
// emitting "## 第 N 页" headings so outline navigation & citations retain page numbers.
func extractPDFMarkdown(data []byte) (out string, retErr error) {
	// Guard against panics in malformed PDFs.
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("PDF 解析异常: %v", r)
		}
	}()

	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("PDF 文件读取失败: %w", err)
	}

	numPages := reader.NumPage()
	if numPages == 0 {
		return "", nil
	}

	var pages []string
	for p := 1; p <= numPages; p++ {
		page := reader.Page(p)
		if page.V.IsNull() {
			continue
		}
		text, err := extractPageText(page)
		if err != nil {
			continue
		}
		text = strings.TrimSpace(normalizeText(text))
		if text == "" {
			continue
		}
		if numPages > 1 {
			pages = append(pages, fmt.Sprintf("## 第 %d 页\n\n%s", p, text))
		} else {
			pages = append(pages, text)
		}
	}

	return strings.Join(pages, "\n\n"), nil
}

func extractPageText(page pdf.Page) (string, error) {
	rows, err := page.GetTextByRow()
	if err == nil && len(rows) > 0 {
		var lines []string
		for _, row := range rows {
			var line strings.Builder
			for _, word := range row.Content {
				line.WriteString(word.S)
			}
			trimmed := strings.TrimSpace(line.String())
			if trimmed != "" {
				lines = append(lines, trimmed)
			}
		}
		joined := strings.Join(lines, "\n")
		if strings.TrimSpace(joined) != "" {
			return joined, nil
		}
	}

	return page.GetPlainText(nil)
}
