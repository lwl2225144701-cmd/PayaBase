package parser

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// assemblePDFBlocks walks lines sequentially and formats all blocks into Markdown.
func assemblePDFBlocks(lines []pdfLine, bodyFS float64) string {
	return joinPDFBlocks(assemblePDFBlockItems(lines, bodyFS))
}

// assemblePDFBlockItems walks lines sequentially and dispatches each block to flat peer
// consumers (table -> code block -> left-label card -> heading -> paragraph), recording
// each block's [botY, topY] vertical span so embedded page images can be interleaved by Y.
func assemblePDFBlockItems(lines []pdfLine, bodyFS float64) []pdfBlock {
	spanY := func(start, count int) (topY, botY float64) {
		topY = lines[start].y
		botY = lines[start].y
		for k := start + 1; k < start+count && k < len(lines); k++ {
			if lines[k].y > topY {
				topY = lines[k].y
			}
			if lines[k].y < botY {
				botY = lines[k].y
			}
		}
		return topY, botY
	}

	var blocks []pdfBlock
	for i := 0; i < len(lines); {
		if tblMD, consumed := tryConsumePDFTable(lines, i, bodyFS); consumed >= 2 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: tblMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if codeMD, consumed := tryConsumePDFCodeBlock(lines, i, bodyFS); consumed >= 2 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: codeMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if cardMD, consumed := tryConsumePDFLeftLabelBlock(lines, i, bodyFS); consumed >= 3 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: cardMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if headingMD, consumed := tryConsumePDFHeading(lines, i, bodyFS); consumed > 0 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: headingMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		paraMD, consumed := consumePDFParagraph(lines, i, bodyFS)
		if consumed <= 0 {
			consumed = 1
		}
		if paraMD != "" {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: paraMD, topY: topY, botY: botY})
		}
		i += consumed
	}
	return blocks
}

func joinPDFBlocks(blocks []pdfBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if s := strings.TrimSpace(b.md); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// tryConsumePDFCodeBlock recognizes multi-line monospace code blocks (>= 2 isMono lines,
// excluding obvious multi-column tables) or bracket-delimited JSON/config blocks ("{".."}" /
// "[".."]"), preserving original line breaks and recovering indentation from xStart offsets.
func tryConsumePDFCodeBlock(lines []pdfLine, start int, bodyFS float64) (string, int) {
	if start+1 >= len(lines) {
		return "", 0
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	first := lines[start]
	if isLargeFontPDFHeading(first, bodyFS) || isObviousPDFTableRow(first) {
		return "", 0
	}

	maxCodeGap := math.Max(32.0, bodyFS*3.4)
	firstTrim := strings.TrimSpace(first.text)

	// Path 1: Bracket-delimited JSON / config block starting with standalone "{" or "[".
	if (firstTrim == "{" || firstTrim == "[") && len(first.cells) <= 1 {
		if consumed := matchBracketCodeBlock(lines, start, bodyFS, maxCodeGap); consumed >= 2 {
			return formatPDFCodeFence(lines[start:start+consumed], bodyFS), consumed
		}
	}

	// Path 2: Contiguous monospace code block (>= 2 isMono lines).
	if !first.isMono {
		return "", 0
	}

	end := start + 1
	monoCount := 1
	lastMonoIdx := start
	for end < len(lines) {
		next := lines[end]
		dy := lines[end-1].y - next.y
		if dy < -4 || dy > maxCodeGap {
			break
		}
		if isLargeFontPDFHeading(next, bodyFS) || isObviousPDFTableRow(next) {
			break
		}
		if next.isMono {
			monoCount++
			lastMonoIdx = end
			end++
			continue
		}
		// Allow a non-mono inline comment (e.g. CJK "// 注释") or closing brace inside an
		// active monospace block without fragmenting the fence.
		if isMonoCodeBridgeLine(next.text) {
			end++
			continue
		}
		break
	}

	// Trim any trailing non-mono bridge lines unless they close a brace/bracket.
	for end-1 > lastMonoIdx {
		t := strings.TrimSpace(lines[end-1].text)
		if t == "}" || t == "]" || t == "}," || t == "]," || t == "};" {
			break
		}
		end--
	}

	consumed := end - start
	if consumed < 2 || monoCount < 2 {
		return "", 0
	}
	return formatPDFCodeFence(lines[start:start+consumed], bodyFS), consumed
}

func isObviousPDFTableRow(ln pdfLine) bool {
	return len(ln.cells) >= 3
}

func isMonoCodeBridgeLine(raw string) bool {
	t := strings.TrimSpace(raw)
	if t == "" {
		return false
	}
	for _, p := range []string{"//", "/*", "* ", "# ", "-- "} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return t == "}" || t == "]" || t == "}," || t == "]," || t == "};"
}

func matchBracketCodeBlock(lines []pdfLine, start int, bodyFS, maxCodeGap float64) int {
	depth := bracketDeltaOutsideStrings(lines[start].text)
	if depth <= 0 {
		return 0
	}
	hasStructureHint := lines[start].isMono
	maxEnd := start + 120
	if maxEnd > len(lines) {
		maxEnd = len(lines)
	}

	for idx := start + 1; idx < maxEnd; idx++ {
		ln := lines[idx]
		dy := lines[idx-1].y - ln.y
		if dy < -4 || dy > maxCodeGap {
			return 0
		}
		if isLargeFontPDFHeading(ln, bodyFS) {
			return 0
		}
		if ln.isMono || strings.Contains(ln.text, ":") || strings.Contains(ln.text, `"`) {
			hasStructureHint = true
		}
		depth += bracketDeltaOutsideStrings(ln.text)
		if depth <= 0 {
			trimmed := strings.TrimSpace(ln.text)
			if strings.HasSuffix(trimmed, "}") || strings.HasSuffix(trimmed, "]") ||
				strings.HasSuffix(trimmed, "},") || strings.HasSuffix(trimmed, "],") ||
				strings.HasSuffix(trimmed, "};") {
				if hasStructureHint {
					return idx - start + 1
				}
			}
			return 0
		}
	}
	return 0
}

func bracketDeltaOutsideStrings(s string) int {
	delta := 0
	inStr := false
	escaped := false
	for _, r := range s {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && inStr {
			escaped = true
			continue
		}
		if r == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch r {
		case '{', '[':
			delta++
		case '}', ']':
			delta--
		}
	}
	return delta
}

func formatPDFCodeFence(blockLines []pdfLine, bodyFS float64) string {
	minX := math.MaxFloat64
	fsSum := 0.0
	fsCount := 0
	for _, ln := range blockLines {
		if ln.xStart < minX {
			minX = ln.xStart
		}
		if ln.fontSize > 0 {
			fsSum += ln.fontSize
			fsCount++
		}
	}
	if minX == math.MaxFloat64 {
		minX = 0
	}
	monoFS := bodyFS
	if fsCount > 0 {
		monoFS = fsSum / float64(fsCount)
	}
	if monoFS <= 0 {
		monoFS = 9.5
	}
	monoCharW := math.Max(4.2, monoFS*0.60)

	rendered := make([]string, 0, len(blockLines))
	for i, ln := range blockLines {
		if i > 0 {
			if dy := blockLines[i-1].y - ln.y; dy > monoFS*2.15 {
				rendered = append(rendered, "")
			}
		}
		indent := int(math.Round((ln.xStart - minX) / monoCharW))
		if indent < 0 {
			indent = 0
		}
		if indent > 32 {
			indent = 32
		}
		text := reconstructPDFCodeLineText(ln, monoCharW)
		rendered = append(rendered, strings.Repeat(" ", indent)+text)
	}

	body := strings.Join(rendered, "\n")
	lang := ""
	trimmed := strings.TrimSpace(body)
	if json.Valid([]byte(trimmed)) || looksLikePDFJSONBlock(trimmed) {
		lang = "json"
	}
	return "```" + lang + "\n" + body + "\n```"
}

func reconstructPDFCodeLineText(ln pdfLine, monoCharW float64) string {
	if len(ln.cells) <= 1 {
		return strings.TrimSpace(ln.text)
	}
	var b strings.Builder
	for i, c := range ln.cells {
		if i > 0 {
			gap := c.xStart - ln.cells[i-1].xEnd
			spaces := int(math.Round(gap / monoCharW))
			if spaces < 1 {
				spaces = 1
			}
			if spaces > 8 {
				spaces = 8
			}
			b.WriteString(strings.Repeat(" ", spaces))
		}
		b.WriteString(strings.TrimSpace(c.text))
	}
	return b.String()
}

func looksLikePDFJSONBlock(trimmed string) bool {
	if len(trimmed) < 4 {
		return false
	}
	startsBracket := strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
	endsBracket := strings.HasSuffix(trimmed, "}") || strings.HasSuffix(trimmed, "]") ||
		strings.HasSuffix(trimmed, "},") || strings.HasSuffix(trimmed, "],")
	return startsBracket && endsBracket && strings.Contains(trimmed, `":`)
}

// tryConsumePDFLeftLabelBlock detects "vertically centered narrow left label/index + multi-line
// right description" cards (3~4 tightly spaced single-cell lines where 1 short line sits in a
// left narrow column vertically bracketed by >= 2 right-aligned lines) and formats them cleanly
// as `- **<label> · <title>**：<desc>` (or `- **<label>**：<desc>` when the right first line
// already ends with sentence punctuation). Works identically for consecutive cards and lonely
// cross-page cards.
func tryConsumePDFLeftLabelBlock(lines []pdfLine, start int, bodyFS float64) (string, int) {
	if start+2 >= len(lines) {
		return "", 0
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	maxAdjGap := math.Max(18.0, bodyFS*2.2)
	rightAlignTol := math.Max(12.0, bodyFS*1.2)
	colSepMin := math.Max(14.0, bodyFS*1.5)

	type parsedCard struct {
		leftIdx    int
		leftCell   pdfCell
		rightLines []pdfLine
		rightMinX  float64
	}

	evalWindow := func(winLen int) (parsedCard, bool) {
		if start+winLen > len(lines) {
			return parsedCard{}, false
		}
		win := lines[start : start+winLen]
		for k, ln := range win {
			if len(ln.cells) != 1 || isLargeFontPDFHeading(ln, bodyFS) {
				return parsedCard{}, false
			}
			if k > 0 {
				dy := win[k-1].y - ln.y
				if dy < -2 || dy > maxAdjGap {
					return parsedCard{}, false
				}
			}
		}

		// Identify the single leftmost narrow label cell; every other line must align in the right column.
		leftIdx := 0
		for k := 1; k < len(win); k++ {
			if win[k].cells[0].xStart < win[leftIdx].cells[0].xStart {
				leftIdx = k
			}
		}
		// Left label must be vertically bracketed between right's first and last lines.
		if leftIdx == 0 || leftIdx == len(win)-1 {
			return parsedCard{}, false
		}

		leftLine := win[leftIdx]
		leftCell := leftLine.cells[0]
		leftText := strings.TrimSpace(leftCell.text)
		if leftText == "" || utf8.RuneCountInString(leftText) > 16 {
			return parsedCard{}, false
		}

		rightMinX := math.MaxFloat64
		rightMaxX := -math.MaxFloat64
		rightMaxY := -math.MaxFloat64
		rightMinY := math.MaxFloat64
		rightLines := make([]pdfLine, 0, len(win)-1)
		for k, ln := range win {
			if k == leftIdx {
				continue
			}
			c := ln.cells[0]
			if c.xStart < rightMinX {
				rightMinX = c.xStart
			}
			if c.xStart > rightMaxX {
				rightMaxX = c.xStart
			}
			if ln.y > rightMaxY {
				rightMaxY = ln.y
			}
			if ln.y < rightMinY {
				rightMinY = ln.y
			}
			rightLines = append(rightLines, ln)
		}

		if len(rightLines) < 2 {
			return parsedCard{}, false
		}
		if rightMaxX-rightMinX > rightAlignTol {
			return parsedCard{}, false
		}
		if leftCell.xEnd+colSepMin > rightMinX {
			return parsedCard{}, false
		}
		if leftLine.y > rightMaxY+1.0 || leftLine.y < rightMinY-1.0 {
			return parsedCard{}, false
		}

		return parsedCard{
			leftIdx:    leftIdx,
			leftCell:   leftCell,
			rightLines: rightLines,
			rightMinX:  rightMinX,
		}, true
	}

	// Evaluate 3-line window first so consecutive 3-line cards (e.g. 01, 02, 03) never greedily
	// swallow the top right line of the next card; promote to 4 lines when needed (either when
	// the left label sits on line index 2 before right's 3rd line, or when line index 2 is an
	// unfinished mid-sentence line whose right-aligned continuation is not starting a new card).
	card, ok3 := evalWindow(3)
	consumed := 3
	if !ok3 {
		card4, ok4 := evalWindow(4)
		if !ok4 {
			return "", 0
		}
		card = card4
		consumed = 4
	} else if card4, ok4 := evalWindow(4); ok4 {
		// Extend 3 -> 4 only when line 2 did not finish a sentence AND line 3 is not the start
		// of the next left-label card.
		prevRight := lines[start+2]
		nextStartsNewCard := start+4 < len(lines) &&
			len(lines[start+4].cells) == 1 &&
			lines[start+3].y-lines[start+4].y <= maxAdjGap &&
			lines[start+4].cells[0].xEnd+colSepMin <= card.rightMinX &&
			utf8.RuneCountInString(strings.TrimSpace(lines[start+4].text)) <= 16
		if !endsWithSentencePunct(prevRight.text) && !nextStartsNewCard {
			card = card4
			consumed = 4
		}
	}

	label := strings.TrimSpace(card.leftCell.text)
	firstRight := strings.TrimSpace(card.rightLines[0].text)
	if endsWithSentencePunct(firstRight) {
		body := firstRight
		for _, rl := range card.rightLines[1:] {
			body = joinPDFTextFragments(body, rl.text)
		}
		return fmt.Sprintf("- **%s**：%s", label, body), consumed
	}

	desc := ""
	for _, rl := range card.rightLines[1:] {
		desc = joinPDFTextFragments(desc, rl.text)
	}
	return fmt.Sprintf("- **%s · %s**：%s", label, firstRight, desc), consumed
}

// tryConsumePDFHeading promotes a single-column large-font heading line to "### 标题" and
// merges immediately following wrapped continuation lines of the same font size (within 10%)
// and tight vertical spacing so multi-line cover titles never split into two headings.
func tryConsumePDFHeading(lines []pdfLine, start int, bodyFS float64) (string, int) {
	first := lines[start]
	if !isLargeFontPDFHeading(first, bodyFS) {
		return "", 0
	}

	merged := strings.TrimSpace(first.text)
	consumed := 1
	baseFS := first.fontSize
	prevY := first.y

	for idx := start + 1; idx < len(lines); idx++ {
		next := lines[idx]
		if len(next.cells) >= 2 {
			break
		}
		if next.fontSize <= 0 || math.Abs(next.fontSize-baseFS) > baseFS*0.10 {
			break
		}
		dy := prevY - next.y
		maxWrapGap := math.Max(baseFS, next.fontSize) * 1.8
		if dy < -2 || dy > maxWrapGap {
			break
		}
		nextTrimmed := strings.TrimSpace(next.text)
		if nextTrimmed == "" || isStandalonePDFPageNumber(nextTrimmed, true) {
			break
		}
		// Never merge a brand-new chapter/numbered heading, list item, or TOC leader entry into the previous title.
		if startsLikePDFBlock(nextTrimmed) || pdfShortHeadingRe.MatchString(nextTrimmed) || isPDFTOCLine(nextTrimmed) || strings.HasPrefix(nextTrimmed, "#") {
			break
		}
		lower := strings.ToLower(nextTrimmed)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			break
		}
		if utf8.RuneCountInString(merged)+utf8.RuneCountInString(nextTrimmed) > 90 {
			break
		}
		// Stop if next actually begins a multi-row table.
		if _, tblConsumed := tryConsumePDFTable(lines, idx, bodyFS); tblConsumed >= 2 {
			break
		}

		merged = joinPDFTextFragments(merged, nextTrimmed)
		prevY = next.y
		consumed++
	}

	if !strings.HasPrefix(merged, "#") {
		merged = "### " + merged
	}
	return merged, consumed
}

// consumePDFParagraph collects contiguous body lines into a single Markdown paragraph until
// hitting a table, large-font heading, annotated paragraph break, font-size shift, list item,
// TOC leader line, or standalone short heading.
func consumePDFParagraph(lines []pdfLine, start int, bodyFS float64) (string, int) {
	first := lines[start]
	para := strings.TrimSpace(first.text)
	consumed := 1
	prevFS := first.fontSize
	prevText := first.text

	for idx := start + 1; idx < len(lines); idx++ {
		ln := lines[idx]
		if _, tblConsumed := tryConsumePDFTable(lines, idx, bodyFS); tblConsumed >= 2 {
			break
		}
		if _, codeConsumed := tryConsumePDFCodeBlock(lines, idx, bodyFS); codeConsumed >= 2 {
			break
		}
		if _, cardConsumed := tryConsumePDFLeftLabelBlock(lines, idx, bodyFS); cardConsumed >= 3 {
			break
		}
		if isLargeFontPDFHeading(ln, bodyFS) {
			break
		}
		fontShifted := prevFS > 0 && ln.fontSize > 0 &&
			(ln.fontSize >= prevFS*1.16 || prevFS >= ln.fontSize*1.16)
		if ln.paraBreak || fontShifted || startsLikePDFBlock(ln.text) ||
			isShortPDFHeadingLine(prevText) || isShortPDFHeadingLine(ln.text) ||
			isPDFTOCLine(prevText) || isPDFTOCLine(ln.text) {
			break
		}

		para = joinPDFTextFragments(para, ln.text)
		prevFS = ln.fontSize
		prevText = ln.text
		consumed++
	}
	return strings.TrimSpace(para), consumed
}

// isLargeFontPDFHeading identifies standalone single-column large-font headings while rejecting
// multi-column rows (such as KPI metric banners "7 99.5% 23ms P1"), page numbers, and URLs.
func isLargeFontPDFHeading(ln pdfLine, bodyFS float64) bool {
	if len(ln.cells) >= 2 {
		return false
	}
	if bodyFS <= 0 || ln.fontSize < bodyFS*1.22 {
		return false
	}
	s := strings.TrimSpace(ln.text)
	if s == "" {
		return false
	}
	runeLen := utf8.RuneCountInString(s)
	if runeLen < 2 || runeLen > 45 {
		return false
	}
	if isStandalonePDFPageNumber(s, true) {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(s)
	if strings.ContainsRune("。！？；，.!?;,…、", lastRune) {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.In(r, unicode.Han) {
			hasLetter = true
			break
		}
	}
	return hasLetter
}
