package parser

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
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
	TotalPages     int
	ExtractedPages int
	FailedPages    []int
	DecodeFailed   bool // true when PDF opened cleanly but every page failed text decoding
}

// extractPDFMarkdown extracts text page-by-page from a PDF using pure Go with
// glyph-coordinate spacing reconstruction, CJK punctuation awareness, 2-column
// gutter separation, ligature normalization, and hyphenation repair.
// Multi-page PDFs emit "## 第 N 页" headings so outline navigation & citations retain page numbers.
func extractPDFMarkdown(data []byte) (string, error) {
	stats, err := extractPDFMarkdownWithStats(data)
	if err != nil {
		return "", err
	}
	return stats.Markdown, nil
}

func extractPDFMarkdownWithStats(data []byte) (stats pdfExtractStats, retErr error) {
	// Guard against panics in malformed PDFs.
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("PDF 解析异常: %v", r)
		}
	}()

	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return stats, fmt.Errorf("PDF 文件读取失败: %w", err)
	}

	numPages := reader.NumPage()
	stats.TotalPages = numPages
	if numPages == 0 {
		return stats, nil
	}

	var pages []string
	var failedPages []int
	for p := 1; p <= numPages; p++ {
		page := reader.Page(p)
		if page.V.IsNull() {
			continue
		}
		text, err := extractPageText(page)
		if err != nil {
			failedPages = append(failedPages, p)
			continue
		}
		text = strings.TrimSpace(normalizeText(text))
		if text == "" {
			continue
		}
		stats.ExtractedPages++
		if numPages > 1 {
			pages = append(pages, fmt.Sprintf("## 第 %d 页\n\n%s", p, text))
		} else {
			pages = append(pages, text)
		}
	}
	stats.FailedPages = failedPages

	if len(pages) == 0 && len(failedPages) > 0 {
		stats.DecodeFailed = true
		return stats, fmt.Errorf("PDF 文本层解析失败（共 %d 页发生解码异常，可能为加密或特殊字体 PDF；请在「模型与连接设置」配置支持识图的默认模型自动兜底）", len(failedPages))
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

func extractPageText(page pdf.Page) (out string, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("page panic: %v", r)
		}
	}()

	content := page.Content()
	if len(content.Text) > 0 {
		if reconstructed := reconstructPDFPageText(content.Text); strings.TrimSpace(reconstructed) != "" {
			return reconstructed, nil
		}
	}

	plain, err := page.GetPlainText(nil)
	if err != nil {
		return "", err
	}
	return pdfLigatureReplacer.Replace(plain), nil
}

type pdfLine struct {
	text      string
	y         float64
	fontSize  float64
	paraBreak bool
}

// reconstructPDFPageText rebuilds readable lines and paragraphs from raw PDF glyphs
// using X/Y/W/FontSize coordinates. When a clean 2-column vertical gutter is detected,
// it separates header / left column / right column / footer so interleaved streams never
// merge two columns onto the same line.
func reconstructPDFPageText(glyphs []pdf.Text) string {
	filtered := make([]pdf.Text, 0, len(glyphs))
	for _, g := range glyphs {
		raw := pdfLigatureReplacer.Replace(g.S)
		if raw == "" || raw == "\n" || raw == "\r" || raw == "\x00" {
			continue
		}
		g.S = raw
		filtered = append(filtered, g)
	}
	if len(filtered) == 0 {
		return ""
	}

	if regions, ok := splitTwoColumnRegions(filtered); ok {
		var parts []string
		for _, reg := range regions {
			if len(reg.glyphs) == 0 {
				continue
			}
			ordered := reg.glyphs
			if reg.sortLines {
				ordered = orderGlyphsReadingFlow(reg.glyphs)
			}
			if txt := reconstructLinearGlyphs(ordered); txt != "" {
				parts = append(parts, txt)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}

	return reconstructLinearGlyphs(filtered)
}

type glyphRegion struct {
	glyphs    []pdf.Text
	sortLines bool
}

// splitTwoColumnRegions detects a vertical whitespace gutter near the middle of a wide PDF page
// and splits glyphs into top header -> left column -> right column -> bottom footer.
func splitTwoColumnRegions(glyphs []pdf.Text) ([]glyphRegion, bool) {
	if len(glyphs) < 40 {
		return nil, false
	}

	minX, maxX := math.MaxFloat64, -math.MaxFloat64
	for _, g := range glyphs {
		if strings.TrimSpace(g.S) == "" {
			continue
		}
		xEnd := glyphXEnd(g)
		if g.X < minX {
			minX = g.X
		}
		if xEnd > maxX {
			maxX = xEnd
		}
	}
	span := maxX - minX
	if span < 280 {
		return nil, false
	}

	const gutterHalf = 6.0
	bestGX := 0.0
	bestCross := math.MaxInt
	bestBodyTop := 0.0
	bestBodyBot := 0.0
	found := false

	startGX := minX + span*0.42
	endGX := minX + span*0.58

	for gx := startGX; gx <= endGX; gx += 4.0 {
		leftCount, rightCount := 0, 0
		leftYMap := make(map[int]struct{})
		rightYMap := make(map[int]struct{})
		maxLeftY, minLeftY := -math.MaxFloat64, math.MaxFloat64
		maxRightY, minRightY := -math.MaxFloat64, math.MaxFloat64

		for _, g := range glyphs {
			if strings.TrimSpace(g.S) == "" {
				continue
			}
			xEnd := glyphXEnd(g)
			yb := int(math.Round(g.Y / 6.0))
			if xEnd <= gx-gutterHalf {
				leftCount++
				leftYMap[yb] = struct{}{}
				if g.Y > maxLeftY {
					maxLeftY = g.Y
				}
				if g.Y < minLeftY {
					minLeftY = g.Y
				}
			} else if g.X >= gx+gutterHalf {
				rightCount++
				rightYMap[yb] = struct{}{}
				if g.Y > maxRightY {
					maxRightY = g.Y
				}
				if g.Y < minRightY {
					minRightY = g.Y
				}
			}
		}

		if leftCount < 20 || rightCount < 20 || len(leftYMap) < 6 || len(rightYMap) < 6 {
			continue
		}

		// Require genuine vertical overlap between left and right columns.
		overlapBands := 0
		for yb := range leftYMap {
			if _, ok := rightYMap[yb]; ok {
				overlapBands++
			}
		}
		if overlapBands < 4 {
			continue
		}

		bodyTop := math.Min(maxLeftY, maxRightY)
		bodyBot := math.Max(minLeftY, minRightY)
		if bodyTop <= bodyBot+30 {
			continue
		}

		// Count glyphs crossing the gutter inside the overlapping 2-column body band.
		bodyTotal, bodyCross := 0, 0
		for _, g := range glyphs {
			if strings.TrimSpace(g.S) == "" {
				continue
			}
			if g.Y > bodyTop+4 || g.Y < bodyBot-4 {
				continue
			}
			bodyTotal++
			xEnd := glyphXEnd(g)
			if !(xEnd <= gx-gutterHalf || g.X >= gx+gutterHalf) {
				bodyCross++
			}
		}
		if bodyTotal == 0 || bodyCross*100 > bodyTotal*3 {
			continue
		}

		if !found || bodyCross < bestCross {
			found = true
			bestCross = bodyCross
			bestGX = gx
			bestBodyTop = bodyTop
			bestBodyBot = bodyBot
		}
	}

	if !found {
		return nil, false
	}

	var header, leftCol, rightCol, footer []pdf.Text
	for _, g := range glyphs {
		switch {
		case g.Y > bestBodyTop+4:
			header = append(header, g)
		case g.Y < bestBodyBot-4:
			footer = append(footer, g)
		case g.X < bestGX:
			leftCol = append(leftCol, g)
		default:
			rightCol = append(rightCol, g)
		}
	}

	return []glyphRegion{
		{glyphs: header, sortLines: true},
		{glyphs: leftCol, sortLines: true},
		{glyphs: rightCol, sortLines: true},
		{glyphs: footer, sortLines: true},
	}, true
}

// orderGlyphsReadingFlow clusters glyphs into horizontal baselines (within a small Y
// tolerance so sub/superscripts stay attached to their line), sorts lines top-to-bottom,
// and sorts glyphs left-to-right inside each line.
func orderGlyphsReadingFlow(glyphs []pdf.Text) []pdf.Text {
	if len(glyphs) <= 1 {
		return glyphs
	}
	type rowCluster struct {
		y      float64
		tol    float64
		glyphs []pdf.Text
	}
	var clusters []rowCluster

	for _, g := range glyphs {
		fs := g.FontSize
		if fs <= 0 {
			fs = 10.0
		}
		tol := math.Max(2.5, fs*0.42)
		placed := false
		for i := range clusters {
			if math.Abs(clusters[i].y-g.Y) <= math.Max(clusters[i].tol, tol) {
				clusters[i].glyphs = append(clusters[i].glyphs, g)
				placed = true
				break
			}
		}
		if !placed {
			clusters = append(clusters, rowCluster{
				y:      g.Y,
				tol:    tol,
				glyphs: []pdf.Text{g},
			})
		}
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		return clusters[i].y > clusters[j].y
	})

	out := make([]pdf.Text, 0, len(glyphs))
	for _, cl := range clusters {
		sort.SliceStable(cl.glyphs, func(i, j int) bool {
			return cl.glyphs[i].X < cl.glyphs[j].X
		})
		out = append(out, cl.glyphs...)
	}
	return out
}

func glyphXEnd(g pdf.Text) float64 {
	if g.W > 0 {
		return g.X + g.W
	}
	fs := g.FontSize
	if fs <= 0 {
		fs = 10.0
	}
	return g.X + fs*0.45*float64(utf8.RuneCountInString(g.S))
}

func reconstructLinearGlyphs(glyphs []pdf.Text) string {
	var lines []pdfLine
	var cur strings.Builder

	hasLast := false
	lastXEnd := 0.0
	lastY := 0.0
	lastFS := 10.0
	lastRune := rune(0)
	curY := 0.0
	curFS := 10.0
	nextParaBreak := false

	flushLine := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			lines = append(lines, pdfLine{
				text:      s,
				y:         curY,
				fontSize:  curFS,
				paraBreak: nextParaBreak,
			})
			nextParaBreak = false
		}
	}

	for _, g := range glyphs {
		raw := g.S
		fs := g.FontSize
		if fs <= 0 {
			fs = lastFS
			if fs <= 0 {
				fs = 10.0
			}
		}

		firstRune, _ := utf8.DecodeRuneInString(raw)

		if hasLast {
			refFS := math.Max(fs, lastFS)
			dy := lastY - g.Y
			absDY := math.Abs(dy)
			gap := g.X - lastXEnd

			newLine := false
			paraBreak := false

			if absDY > math.Max(2.0, refFS*0.48) {
				newLine = true
				// Large downward drop or jumping back up to a new column starts a new paragraph.
				if dy > math.Max(14.0, refFS*1.55) || dy < -math.Max(24.0, refFS*3.0) {
					paraBreak = true
				}
			} else if gap < -math.Max(12.0, refFS*1.6) {
				// Significant backward X jump on a similar Y baseline also starts a new line.
				newLine = true
			}

			if newLine {
				flushLine()
				if paraBreak {
					nextParaBreak = true
				}
				curY = g.Y
				curFS = fs
			} else {
				// Decide whether horizontal gap represents a word space.
				spaceThresh := math.Max(1.1, refFS*0.16)
				// Adjacent CJK ideographs or Chinese punctuation should not get spurious narrow spaces.
				if isCJKOrPunct(lastRune) && isCJKOrPunct(firstRune) {
					spaceThresh = math.Max(3.5, refFS*0.55)
				}
				if gap > spaceThresh && !unicode.IsSpace(lastRune) && !unicode.IsSpace(firstRune) {
					cur.WriteByte(' ')
				}
			}
		} else {
			curY = g.Y
			curFS = fs
		}

		cur.WriteString(raw)
		hasLast = true
		lastY = g.Y
		lastFS = fs
		lastXEnd = glyphXEnd(g)
		lastRune, _ = utf8.DecodeLastRuneInString(raw)
	}
	flushLine()

	if len(lines) == 0 {
		return ""
	}

	// Merge wrapped lines inside the same paragraph and repair line-end English hyphenation.
	var paragraphs []string
	var para strings.Builder

	flushPara := func() {
		s := strings.TrimSpace(para.String())
		para.Reset()
		if s != "" {
			paragraphs = append(paragraphs, s)
		}
	}

	for i, ln := range lines {
		if i > 0 && ln.paraBreak {
			flushPara()
		}
		if para.Len() == 0 {
			para.WriteString(ln.text)
			continue
		}

		prev := para.String()
		prevLast, _ := utf8.DecodeLastRuneInString(prev)
		nextFirst, _ := utf8.DecodeRuneInString(ln.text)

		// De-hyphenate wrapped English words like "algorith-" + "ms".
		if prevLast == '-' && len(prev) >= 2 && unicode.IsLetter(nextFirst) && unicode.IsLower(nextFirst) {
			beforeHyphen, _ := utf8.DecodeLastRuneInString(prev[:len(prev)-1])
			if unicode.IsLetter(beforeHyphen) {
				trimmed := prev[:len(prev)-1]
				para.Reset()
				para.WriteString(trimmed)
				para.WriteString(ln.text)
				continue
			}
		}

		// Preserve explicit breaks before list/bullet items or figure/table labels.
		if startsLikePDFBlock(ln.text) {
			flushPara()
			para.WriteString(ln.text)
			continue
		}

		if isCJKOrPunct(prevLast) && isCJKOrPunct(nextFirst) {
			para.WriteString(ln.text)
		} else {
			para.WriteByte(' ')
			para.WriteString(ln.text)
		}
	}
	flushPara()

	return strings.Join(paragraphs, "\n\n")
}

// isCJKOrPunct returns true for CJK ideographs, kana, and full-width/Chinese punctuation
// so punctuation adjacent to Han characters does not receive spurious English spaces.
func isCJKOrPunct(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
		return true
	}
	if (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
		return true
	}
	return strings.ContainsRune("“”‘’—…·", r)
}

func startsLikePDFBlock(s string) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "•") || strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") {
		return true
	}
	if strings.HasPrefix(s, "Fig.") || strings.HasPrefix(s, "Figure ") || strings.HasPrefix(s, "Table ") {
		return true
	}
	return false
}
