package parser

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var pdfLigatureReplacer = strings.NewReplacer(
	"\uFB00", "ff",
	"\uFB01", "fi",
	"\uFB02", "fl",
	"\uFB03", "ffi",
	"\uFB04", "ffl",
	"\u00A0", " ",
)

type pdfExtractStats struct {
	Markdown       string
	Assets         []ExtractedAsset
	TotalPages     int
	ExtractedPages int
	FailedPages    []int
	DecodeFailed   bool // true when PDF opened cleanly but every page failed text decoding
}

// extractPDFMarkdown extracts text page-by-page from a PDF using embedded WASM PDFium
// with visual reading-order clustering, CJK punctuation awareness, 2-column gutter separation,
// GFM table column reconstruction, code block preservation, cross-page header/footer denoising,
// and heading promotion.
func extractPDFMarkdown(data []byte) (string, error) {
	stats, err := extractPDFMarkdownWithStats(data, "", nil)
	if err != nil {
		return "", err
	}
	return appendFallbackImageTexts(stats.Markdown, stats.Assets, nil), nil
}

func extractPDFMarkdownWithStats(
	data []byte,
	assetURLPrefix string,
	onProgress func(done, total int, stage string),
) (stats pdfExtractStats, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("PDF 解析异常: %v", r)
		}
	}()

	pageGlyphs, numPages, err := extractGlyphsWithPDFiumWithProgress(data, onProgress)
	if err != nil {
		return stats, err
	}
	stats.TotalPages = numPages
	if numPages == 0 {
		return stats, nil
	}

	// Count total visible text runes across the whole PDF so completely textless pure scanned
	// PDFs do not emit raw page-scan images as fake text and still trigger VLM auto-escalation.
	totalTextRunes := 0
	for _, pg := range pageGlyphs {
		if pg.Err != nil {
			continue
		}
		for _, g := range pg.Glyphs {
			totalTextRunes += countNonSpaceRunes(g.S)
		}
	}
	emitImages := totalTextRunes > 0

	type extractedPDFPage struct {
		pageNo int
		text   string
	}

	var rawPages []extractedPDFPage
	var failedPages []int
	seenAsset := make(map[string]struct{})

	for _, pg := range pageGlyphs {
		if pg.Err != nil {
			failedPages = append(failedPages, pg.PageNo)
			continue
		}
		var pageImages []pdfPageImage
		if emitImages && len(pg.Images) > 0 {
			pageImages = append([]pdfPageImage(nil), pg.Images...)
		}
		text := reconstructPDFPageTextWithImages(pg.Glyphs, pageImages, assetURLPrefix)
		text = strings.TrimSpace(normalizeText(text))
		if text == "" {
			continue
		}
		rawPages = append(rawPages, extractedPDFPage{pageNo: pg.PageNo, text: text})
		for _, img := range pageImages {
			if img.Filename == "" || len(img.Data) == 0 {
				continue
			}
			if _, dup := seenAsset[img.Filename]; dup {
				continue
			}
			seenAsset[img.Filename] = struct{}{}
			stats.Assets = append(stats.Assets, ExtractedAsset{
				Filename:     img.Filename,
				MIMEType:     "image/png",
				Data:         img.Data,
				FallbackText: img.FallbackText,
			})
		}
	}
	stats.FailedPages = failedPages

	if len(rawPages) == 0 && len(failedPages) > 0 {
		stats.DecodeFailed = true
		return stats, fmt.Errorf("PDF 文本层解析失败（共 %d 页发生解码异常，可能为加密或特殊字体 PDF；请在「模型与连接设置」配置支持识图的默认模型自动兜底）", len(failedPages))
	}

	// Denoise cross-page repeated headers/footers (>=40% page frequency when >=3 pages)
	// and standalone page-number lines before assembling Markdown.
	rawTexts := make([]string, len(rawPages))
	for i, rp := range rawPages {
		rawTexts[i] = rp.text
	}
	cleanedTexts := denoisePDFPages(rawTexts)

	var pages []string
	for i, rp := range rawPages {
		cleaned := strings.TrimSpace(cleanedTexts[i])
		if cleaned == "" {
			continue
		}
		stats.ExtractedPages++
		if numPages > 1 {
			pages = append(pages, fmt.Sprintf("## 第 %d 页\n\n%s", rp.pageNo, cleaned))
		} else {
			pages = append(pages, cleaned)
		}
	}

	if len(failedPages) > 0 {
		pageNums := make([]string, 0, len(failedPages))
		for _, pn := range failedPages {
			pageNums = append(pageNums, strconv.Itoa(pn))
		}
		pages = append(pages, fmt.Sprintf("> 注：第 %s 页文本层解析异常已跳过（可能为加密字体或特殊编码页）。", strings.Join(pageNums, "、")))
	}

	stats.Markdown = strings.Join(pages, "\n\n")
	return stats, nil
}

var (
	pdfEdgeDigitsRe       = regexp.MustCompile(`\d+`)
	pdfEdgeSpaceRe        = regexp.MustCompile(`\s+`)
	pdfExplicitPageNumRe  = regexp.MustCompile(`(?i)^(?:第\s*\d+\s*页(?:\s*[/／]\s*共?\s*\d+\s*页?|\s*[（(]?\s*共\s*\d+\s*页\s*[）)]?)?|共\s*\d+\s*页\s*第\s*\d+\s*页|page\s*\d+(?:\s*(?:of|/)\s*\d+)?|p\.?\s*\d+|\d+\s*/\s*\d+)$`)
	pdfBarePageNumRe      = regexp.MustCompile(`^[-—–·•]?\s*\d{1,3}\s*[-—–·•]?$`)
	pdfLeadingHeadingHash = regexp.MustCompile(`^#{1,6}\s+`)
	pdfNumberedListRe     = regexp.MustCompile(`^(?:\d+[.、)）]|[（(]\d+[）)])\s*\S`)
	pdfShortHeadingRe     = regexp.MustCompile(`^(?:第[一二三四五六七八九十百零\d]+[章节篇部条]|[一二三四五六七八九十]+[、.]|\d+(?:\.\d+){1,3}\s+\S)`)
	pdfTOCLeaderLineRe    = regexp.MustCompile(`(?:\.{3,}|…{2,}|·{3,})\s*\d{1,4}\s*$`)
)

func normalizePDFEdgeLine(raw string) string {
	s := strings.TrimSpace(raw)
	s = pdfLeadingHeadingHash.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ToLower(s)
	s = pdfEdgeDigitsRe.ReplaceAllString(s, "#")
	s = pdfEdgeSpaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func isStandalonePDFPageNumber(raw string, allowBareDigits bool) bool {
	s := strings.TrimSpace(raw)
	s = pdfLeadingHeadingHash.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 32 {
		return false
	}
	if pdfExplicitPageNumRe.MatchString(s) {
		return true
	}
	if allowBareDigits && pdfBarePageNumRe.MatchString(s) {
		return true
	}
	return false
}

// denoisePDFPages removes repeated cross-page headers/footers (>=40% frequency on >=3-page PDFs)
// and standalone page-number lines while keeping paragraph spacing intact.
func denoisePDFPages(pages []string) []string {
	if len(pages) == 0 {
		return pages
	}

	pageLines := make([][]string, len(pages))
	nonEmptyIdx := make([][]int, len(pages))
	for i, p := range pages {
		lines := strings.Split(p, "\n")
		pageLines[i] = lines
		for idx, ln := range lines {
			if strings.TrimSpace(ln) != "" {
				nonEmptyIdx[i] = append(nonEmptyIdx[i], idx)
			}
		}
	}

	headerFreq := make(map[string]int)
	footerFreq := make(map[string]int)
	minPages := 0
	if len(pages) >= 3 {
		minPages = int(math.Ceil(float64(len(pages)) * 0.40))
		if minPages < 2 {
			minPages = 2
		}
		for i := range pages {
			ne := nonEmptyIdx[i]
			if len(ne) == 0 {
				continue
			}
			seenH := make(map[string]struct{})
			for k := 0; k < 2 && k < len(ne); k++ {
				line := strings.TrimSpace(pageLines[i][ne[k]])
				if utf8.RuneCountInString(line) > 80 || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "![") || strings.HasPrefix(line, "```") {
					continue
				}
				if norm := normalizePDFEdgeLine(line); norm != "" {
					seenH[norm] = struct{}{}
				}
			}
			for norm := range seenH {
				headerFreq[norm]++
			}

			seenF := make(map[string]struct{})
			for k := 0; k < 2 && k < len(ne); k++ {
				line := strings.TrimSpace(pageLines[i][ne[len(ne)-1-k]])
				if utf8.RuneCountInString(line) > 80 || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "![") || strings.HasPrefix(line, "```") {
					continue
				}
				if norm := normalizePDFEdgeLine(line); norm != "" {
					seenF[norm] = struct{}{}
				}
			}
			for norm := range seenF {
				footerFreq[norm]++
			}
		}
	}

	out := make([]string, len(pages))
	for i := range pages {
		ne := nonEmptyIdx[i]
		if len(ne) == 0 {
			out[i] = ""
			continue
		}
		topEdge := make(map[int]bool)
		botEdge := make(map[int]bool)
		for k := 0; k < 2 && k < len(ne); k++ {
			topEdge[ne[k]] = true
			botEdge[ne[len(ne)-1-k]] = true
		}

		kept := make([]string, 0, len(pageLines[i]))
		prevBlank := true
		droppedTopHeaderNorm := make(map[string]bool)
		for idx, ln := range pageLines[i] {
			trimmed := strings.TrimSpace(ln)
			if trimmed == "" {
				if !prevBlank {
					kept = append(kept, "")
					prevBlank = true
				}
				continue
			}

			// Never strip promoted headings ("# ..."), embedded images, or code fences as headers/footers.
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "![") || strings.HasPrefix(trimmed, "```") {
				kept = append(kept, ln)
				prevBlank = false
				continue
			}

			drop := false
			isEdge := topEdge[idx] || botEdge[idx]
			if isStandalonePDFPageNumber(trimmed, isEdge) {
				drop = true
			} else if minPages > 0 {
				norm := normalizePDFEdgeLine(trimmed)
				if topEdge[idx] && headerFreq[norm] >= minPages && !droppedTopHeaderNorm[norm] {
					drop = true
					droppedTopHeaderNorm[norm] = true
				} else if botEdge[idx] && footerFreq[norm] >= minPages {
					drop = true
				}
			}
			if drop {
				continue
			}
			kept = append(kept, ln)
			prevBlank = false
		}
		out[i] = strings.TrimSpace(strings.Join(kept, "\n"))
	}
	return out
}

func countNonSpaceRunes(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// isCJKOrPunct returns true for CJK ideographs, kana, and full-width/Chinese punctuation
// so punctuation adjacent to Han characters does not receive spurious English spaces.
func isCJKOrPunct(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
		return true
	}
	return isCJKPunct(r)
}

func isCJKPunct(r rune) bool {
	if (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
		return true
	}
	return strings.ContainsRune("“”‘’—…·", r)
}

func isCJKNoLeadSpacePunct(r rune) bool {
	return strings.ContainsRune("，。！？：；、）》」】”’", r)
}

func endsWithSentencePunct(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune("。！？；.!?:：", lastRune)
}

// joinPDFTextFragments joins two wrapped line fragments cleanly: de-hyphenates split English
// words, joins adjacent CJK / Chinese punctuation without spaces, and inserts a space otherwise.
func joinPDFTextFragments(prev, next string) string {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if prev == "" {
		return next
	}
	if next == "" {
		return prev
	}
	prevLast, _ := utf8.DecodeLastRuneInString(prev)
	nextFirst, _ := utf8.DecodeRuneInString(next)

	// De-hyphenate wrapped English words like "algorith-" + "ms".
	if prevLast == '-' && len(prev) >= 2 && unicode.IsLetter(nextFirst) && unicode.IsLower(nextFirst) {
		beforeHyphen, _ := utf8.DecodeLastRuneInString(prev[:len(prev)-1])
		if unicode.IsLetter(beforeHyphen) {
			return prev[:len(prev)-1] + next
		}
	}

	if (isCJKOrPunct(prevLast) && isCJKOrPunct(nextFirst)) ||
		isCJKNoLeadSpacePunct(nextFirst) ||
		isCJKPunct(prevLast) {
		return prev + next
	}
	return prev + " " + next
}

func startsLikePDFBlock(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	// Bullet markers (including middot ·, solid/hollow circles, squares, dashes).
	for _, prefix := range []string{"•", "·", "●", "▪", "◦", "■", "◆", "▸", "➢", "✓", "- ", "* ", "+ "} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	// Numbered lists: "1. ", "2、", "(1)", "（1）"
	if pdfNumberedListRe.MatchString(s) {
		return true
	}
	// Figure & table captions
	for _, prefix := range []string{"Fig.", "Figure ", "Table ", "图 ", "表 ", "图1", "图2", "表1", "表2"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// isPDFTOCLine identifies table-of-contents entries ending with dot/ellipsis/middot leaders
// and a page number (e.g. "2 总体技术架构 ...... 6" or "附录 A …… 15").
func isPDFTOCLine(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > 120 {
		return false
	}
	return pdfTOCLeaderLineRe.MatchString(trimmed)
}

// isShortPDFHeadingLine detects short chapter/numbered/colon subheadings so they stay
// cleanly separated from surrounding body paragraphs without gluing.
func isShortPDFHeadingLine(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	runeLen := utf8.RuneCountInString(s)
	if runeLen < 2 || runeLen > 32 {
		return false
	}
	if pdfShortHeadingRe.MatchString(s) {
		lastRune, _ := utf8.DecodeLastRuneInString(s)
		if !strings.ContainsRune("。！？；，.!?;,", lastRune) {
			return true
		}
	}
	return false
}
