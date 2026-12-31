package parser

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"payabase/internal/db"
)

const (
	defaultMaxSectionRunes     = 4000
	defaultHeadinglessMaxRunes = 1200
)

var (
	htmlImgTagRe    = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	htmlSrcAttrRe   = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)'|([^\s>]+))`)
	htmlAltAttrRe   = regexp.MustCompile(`(?i)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	htmlAlignDivRe  = regexp.MustCompile(`(?i)^\s*</?(?:div|p)(?:\s+align\s*=\s*["']?(?:center|left|right)["']?)?\s*>\s*$`)
	htmlAnchorRe    = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]+)"|'([^']+)')[^>]*>([^<]*)</a>`)
	htmlStrongRe    = regexp.MustCompile(`(?is)<(?:strong|b)>([^<]*?)</(?:strong|b)>`)
	htmlEmRe        = regexp.MustCompile(`(?is)<(?:em|i)>([^<]*?)</(?:em|i)>`)
	htmlDelRe       = regexp.MustCompile(`(?is)<(?:del|s)>([^<]*?)</(?:del|s)>`)
	htmlCodeRe      = regexp.MustCompile(`(?is)<code>([^<]*?)</code>`)
	htmlUnderlineRe = regexp.MustCompile(`(?is)<u>([^<]*?)</u>`)
	htmlSupSubRe    = regexp.MustCompile(`(?is)</?(?:sup|sub)>`)
	htmlBrRe        = regexp.MustCompile(`(?i)<br\s*/?>`)
	htmlCodeSpanRe = regexp.MustCompile("`[^`\\n]+`")
	htmlCaptionPRe = regexp.MustCompile(`(?i)^\s*<p(?:\s+align\s*=\s*["']?(?:center|left|right)["']?)?\s*>(.*?)</p>\s*$`)

	// Heuristic heading patterns used only when a document has zero ATX (#) headings.
	reZHChapter = regexp.MustCompile(`^第[一二三四五六七八九十百千万0-9]+[章节篇部](?:[\s:：]+.+)?$`)
	reZHNumL1   = regexp.MustCompile(`^[一二三四五六七八九十]+、\S+`)
	reZHNumL2   = regexp.MustCompile(`^[（(][一二三四五六七八九十]+[）)]\s*\S+`)
	reNumSecL1  = regexp.MustCompile(`^\d{1,2}\.\s+[A-Z\p{Han}]\S*`)
	reNumSecL2  = regexp.MustCompile(`^\d{1,2}\.\d{1,2}\.?\s+\S+`)
	reNumSecL3  = regexp.MustCompile(`^\d{1,2}\.\d{1,2}\.\d{1,2}\.?\s+\S+`)
	reSetextH1         = regexp.MustCompile(`^={3,}\s*$`)
	reSetextH2         = regexp.MustCompile(`^-{3,}\s*$`)
	reTOCDots          = regexp.MustCompile(`(?:\.\s*){3,}`)
	reSyntheticPDFPage = regexp.MustCompile(`^第\s*\d+\s*页$`)
	reTableSepCell     = regexp.MustCompile(`^\s*:?-{3,}:?\s*$`)
)

// normalizeHTMLImages converts common inline HTML tags (<img>, <strong>, <em>, <u>,
// <code>, <del>, <a>, <sup>/<sub>, <br>, and figure caption <p>/<div align=...>)
// outside fenced code blocks and inline code into clean standard Markdown.
func normalizeHTMLImages(content string) string {
	if !strings.Contains(content, "<") && !strings.Contains(content, "&nbsp;") {
		return content
	}

	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	fenceMarker := ""

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if strings.HasPrefix(trimmed, fenceMarker) {
				inFence = false
				fenceMarker = ""
			}
			out = append(out, line)
			continue
		}
		if inFence {
			out = append(out, line)
			continue
		}

		// Strip bare <div align="center"> / </div> / <p align="center"> / </p> wrapper lines.
		if htmlAlignDivRe.MatchString(line) {
			continue
		}

		// Unwrap standalone figure/table caption paragraphs like <p>图 4.1 ...</p> or <p align="center">...</p>.
		if m := htmlCaptionPRe.FindStringSubmatch(line); len(m) == 2 {
			inner := strings.TrimSpace(normalizeInlineHTMLFragment(m[1]))
			if inner != "" {
				out = append(out, inner)
			}
			continue
		}

		out = append(out, normalizeInlineHTMLFragment(line))
	}

	return strings.Join(out, "\n")
}

// normalizeInlineHTMLFragment converts inline HTML tags while preserving inline backtick code spans
// (including code spans nested inside <strong>...</strong> such as <strong>工具 (`{tools}`)</strong>).
func normalizeInlineHTMLFragment(line string) string {
	if !strings.Contains(line, "<") && !strings.Contains(line, "&nbsp;") {
		return line
	}

	var codeSpans []string
	seg := htmlCodeSpanRe.ReplaceAllStringFunc(line, func(span string) string {
		idx := len(codeSpans)
		codeSpans = append(codeSpans, span)
		return fmt.Sprintf("\x00PBCS%d\x00", idx)
	})

	if strings.Contains(strings.ToLower(seg), "<img") {
		seg = htmlImgTagRe.ReplaceAllStringFunc(seg, func(tag string) string {
			sm := htmlSrcAttrRe.FindStringSubmatch(tag)
			if len(sm) == 0 {
				return tag
			}
			src := sm[1]
			if src == "" {
				src = sm[2]
			}
			if src == "" {
				src = sm[3]
			}
			src = strings.TrimSpace(src)
			if src == "" {
				return tag
			}
			alt := ""
			if am := htmlAltAttrRe.FindStringSubmatch(tag); len(am) > 0 {
				alt = strings.TrimSpace(am[1])
				if alt == "" {
					alt = strings.TrimSpace(am[2])
				}
			}
			alt = strings.NewReplacer("[", " ", "]", " ").Replace(alt)
			return fmt.Sprintf("![%s](%s)", alt, src)
		})
	}
	seg = htmlAnchorRe.ReplaceAllStringFunc(seg, func(m string) string {
		sm := htmlAnchorRe.FindStringSubmatch(m)
		if len(sm) < 4 {
			return m
		}
		href := sm[1]
		if href == "" {
			href = sm[2]
		}
		text := strings.TrimSpace(sm[3])
		if text == "" {
			text = href
		}
		return fmt.Sprintf("[%s](%s)", text, strings.TrimSpace(href))
	})
	seg = htmlCodeRe.ReplaceAllString(seg, "`$1`")
	seg = htmlStrongRe.ReplaceAllStringFunc(seg, func(m string) string {
		sm := htmlStrongRe.FindStringSubmatch(m)
		if len(sm) < 2 || strings.TrimSpace(sm[1]) == "" {
			return ""
		}
		return "**" + strings.TrimSpace(sm[1]) + "**"
	})
	seg = htmlEmRe.ReplaceAllStringFunc(seg, func(m string) string {
		sm := htmlEmRe.FindStringSubmatch(m)
		if len(sm) < 2 || strings.TrimSpace(sm[1]) == "" {
			return ""
		}
		return "*" + strings.TrimSpace(sm[1]) + "*"
	})
	seg = htmlDelRe.ReplaceAllStringFunc(seg, func(m string) string {
		sm := htmlDelRe.FindStringSubmatch(m)
		if len(sm) < 2 || strings.TrimSpace(sm[1]) == "" {
			return ""
		}
		return "~~" + strings.TrimSpace(sm[1]) + "~~"
	})
	seg = htmlUnderlineRe.ReplaceAllString(seg, "$1")
	seg = htmlSupSubRe.ReplaceAllString(seg, "")
	seg = htmlBrRe.ReplaceAllString(seg, "  \n")
	seg = strings.ReplaceAll(seg, "&nbsp;", " ")

	for i, span := range codeSpans {
		seg = strings.ReplaceAll(seg, fmt.Sprintf("\x00PBCS%d\x00", i), span)
	}
	if strings.HasPrefix(strings.TrimSpace(seg), "![") {
		return strings.TrimSpace(seg)
	}
	return seg
}

type rawSection struct {
	heading   string
	level     int
	startLine int
	endLine   int
	lines     []string
	hasBody   bool
}

// sectionizeMarkdown splits Markdown/plain text along ATX headings (#..######)
// while respecting fenced code blocks and maintaining hierarchical heading paths.
// When a document has zero ATX headings (e.g. plain .txt, unstyled .docx, RFC specs),
// it falls back to conservative heuristic heading detection (Setext / numbered / Chinese
// chapter headings), and for truly heading-less prose applies tighter paragraph/sentence
// chunking with synthesized first-sentence preview headings.
func sectionizeMarkdown(content string, maxRunes int) []db.DocSection {
	if maxRunes <= 0 {
		maxRunes = defaultMaxSectionRunes
	}

	lines := strings.Split(content, "\n")
	hasSemanticATX, hasSyntheticPDFPages := analyzeATXHeadings(lines)
	// When a PDF already has semantic ATX headings (e.g. promoted ### headings),
	// keep "## 第 N 页" markers inside the current section so cross-page chapters and
	// tables stay intact while preserving line numbers and page-number inference.
	// Only split on "## 第 N 页" when the document has zero semantic ATX headings.
	skipSyntheticPageSplit := hasSemanticATX && hasSyntheticPDFPages

	var rawSections []rawSection

	// Heading stack for breadcrumb paths (level 1..6).
	var headingStack [7]string
	current := rawSection{
		heading:   "正文",
		level:     0,
		startLine: 1,
	}

	inFence := false
	fenceMarker := ""

	hasNonEmptyLines := func(ls []string) bool {
		for _, l := range ls {
			if strings.TrimSpace(l) != "" {
				return true
			}
		}
		return false
	}

	// transitionToHeading switches to a new heading without emitting heading-only empty
	// shell sections. Only sections with substantive body content are flushed; otherwise
	// preceding cover/subtitle or page-marker lines are carried into the next section so
	// no text is lost from FTS5 search and line ranges remain exact.
	transitionToHeading := func(lvl int, title string, lineNo int, headingLines []string) {
		var carried []string
		startLine := lineNo
		if current.hasBody {
			current.endLine = lineNo - 1
			rawSections = append(rawSections, current)
		} else if hasNonEmptyLines(current.lines) {
			carried = append(carried, current.lines...)
			startLine = current.startLine
		}

		headingStack[lvl] = title
		for k := lvl + 1; k <= 6; k++ {
			headingStack[k] = ""
		}

		secLines := make([]string, 0, len(carried)+len(headingLines))
		secLines = append(secLines, carried...)
		secLines = append(secLines, headingLines...)
		current = rawSection{
			heading:   buildHeadingPath(headingStack, lvl),
			level:     lvl,
			startLine: startLine,
			lines:     secLines,
			hasBody:   false,
		}
	}

	for idx := 0; idx < len(lines); idx++ {
		line := lines[idx]
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)

		// Track fenced code blocks (``` or ~~~).
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if strings.HasPrefix(trimmed, fenceMarker) {
				inFence = false
				fenceMarker = ""
			}
			current.lines = append(current.lines, line)
			current.hasBody = true
			continue
		}

		if !inFence {
			if lvl, title, ok := parseATXHeading(line); ok {
				if skipSyntheticPageSplit && reSyntheticPDFPage.MatchString(title) {
					current.lines = append(current.lines, line)
					continue
				}
				transitionToHeading(lvl, title, lineNo, []string{line})
				continue
			}

			// Run heuristic heading detection when the doc has no semantic ATX headings,
			// or inside multi-page PDFs (so chapter/numbered headings remain indexed even
			// when large-font headings were promoted to ###).
			if !hasSemanticATX || hasSyntheticPDFPages {
				if lvl, title, consumeNext, ok := detectHeuristicHeading(lines, idx); ok {
					effectiveLvl := lvl
					if hasSyntheticPDFPages && !skipSyntheticPageSplit {
						// Nest detected PDF chapter/section headings under "## 第 N 页".
						effectiveLvl = lvl + 2
						if effectiveLvl > 6 {
							effectiveLvl = 6
						}
					}
					secLines := []string{line}
					if consumeNext && idx+1 < len(lines) {
						idx++
						secLines = append(secLines, lines[idx])
					}
					transitionToHeading(effectiveLvl, title, lineNo, secLines)
					continue
				}
			}
		}

		current.lines = append(current.lines, line)
		if inFence || trimmed != "" {
			current.hasBody = true
		}
	}

	// Flush the final section. If the tail only holds heading-only / page-marker lines,
	// attach them to the previous section instead of emitting an empty shell section
	// (unless the entire document has no body lines at all).
	if current.hasBody || (len(rawSections) == 0 && hasNonEmptyLines(current.lines)) {
		current.endLine = len(lines)
		rawSections = append(rawSections, current)
	} else if len(rawSections) > 0 && hasNonEmptyLines(current.lines) {
		last := &rawSections[len(rawSections)-1]
		last.lines = append(last.lines, current.lines...)
		last.endLine = len(lines)
	}

	// Truly heading-less document: tighten chunk size so BM25 & citation highlighting stay sharp.
	allHeadingless := len(rawSections) > 0
	for _, rs := range rawSections {
		if rs.level > 0 {
			allHeadingless = false
			break
		}
	}
	effectiveMax := maxRunes
	if allHeadingless && maxRunes == defaultMaxSectionRunes {
		effectiveMax = defaultHeadinglessMaxRunes
	}

	// Convert raw sections into final numbered DocSections, splitting oversized ones
	// smoothly on paragraph or sentence boundaries (without splitting inside fenced code blocks).
	var result []db.DocSection
	secNo := 0
	for _, rs := range rawSections {
		parts := splitOversizedSection(rs, effectiveMax)
		for partIdx, part := range parts {
			secNo++
			text := strings.TrimSpace(strings.Join(part.lines, "\n"))
			heading := part.heading
			if allHeadingless && part.level == 0 {
				heading = buildHeadinglessPreview(secNo, text)
			} else if len(parts) > 1 {
				heading = fmt.Sprintf("%s (%d/%d)", part.heading, partIdx+1, len(parts))
			}
			result = append(result, db.DocSection{
				SectionNo: secNo,
				Heading:   heading,
				Level:     part.level,
				StartLine: part.startLine,
				EndLine:   part.endLine,
				Content:   text,
				CharCount: utf8.RuneCountInString(text),
			})
		}
	}
	return result
}

func analyzeATXHeadings(lines []string) (hasSemanticATX bool, hasSyntheticPDFPages bool) {
	inFence := false
	fenceMarker := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if strings.HasPrefix(trimmed, fenceMarker) {
				inFence = false
				fenceMarker = ""
			}
			continue
		}
		if !inFence {
			if _, title, ok := parseATXHeading(line); ok {
				if reSyntheticPDFPage.MatchString(title) {
					hasSyntheticPDFPages = true
				} else {
					hasSemanticATX = true
				}
			}
		}
	}
	return hasSemanticATX, hasSyntheticPDFPages
}

func parseATXHeading(line string) (level int, title string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	i := 0
	for i < len(trimmed) && i < 6 && trimmed[i] == '#' {
		i++
	}
	// ATX headings require space/tab after hashes (or end of line).
	if i == 0 || i >= len(trimmed) || (trimmed[i] != ' ' && trimmed[i] != '\t') {
		return 0, "", false
	}
	title = strings.TrimSpace(strings.TrimRight(trimmed[i:], "# \t"))
	if title == "" {
		return 0, "", false
	}
	return i, title, true
}

func detectHeuristicHeading(lines []string, idx int) (level int, title string, consumeNext bool, ok bool) {
	raw := lines[idx]
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "![") || strings.HasPrefix(trimmed, "|") {
		return 0, "", false, false
	}

	// 1. Setext heading (next line is === or ---).
	if idx+1 < len(lines) && utf8.RuneCountInString(trimmed) <= 64 {
		nextTrimmed := strings.TrimSpace(lines[idx+1])
		if reSetextH1.MatchString(nextTrimmed) {
			return 1, trimmed, true, true
		}
		if reSetextH2.MatchString(nextTrimmed) && !strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "*") {
			return 2, trimmed, true, true
		}
	}

	// Conservative standalone checks for structural / numbered headings.
	runeLen := utf8.RuneCountInString(trimmed)
	if runeLen < 2 || runeLen > 56 {
		return 0, "", false, false
	}
	// Reject Table-of-Contents lines containing dotted leaders like ". . . . 12".
	if reTOCDots.MatchString(trimmed) {
		return 0, "", false, false
	}
	// Reject normal prose sentences ending with punctuation.
	lastRune, _ := utf8.DecodeLastRuneInString(trimmed)
	if strings.ContainsRune("。！？，；;,", lastRune) {
		return 0, "", false, false
	}

	prevBlank := idx == 0 || strings.TrimSpace(lines[idx-1]) == ""
	// Indented lines inside paragraphs/code blocks are usually not headings.
	if strings.HasPrefix(raw, "  ") || strings.HasPrefix(raw, "\t") {
		return 0, "", false, false
	}

	if reZHChapter.MatchString(trimmed) {
		return 1, trimmed, false, true
	}
	if reZHNumL1.MatchString(trimmed) && prevBlank {
		return 1, trimmed, false, true
	}
	if reZHNumL2.MatchString(trimmed) && prevBlank {
		return 2, trimmed, false, true
	}
	if prevBlank {
		if reNumSecL3.MatchString(trimmed) && lastRune != '.' {
			return 3, collapseSpaces(trimmed), false, true
		}
		if reNumSecL2.MatchString(trimmed) && lastRune != '.' {
			return 2, collapseSpaces(trimmed), false, true
		}
		if reNumSecL1.MatchString(trimmed) && lastRune != '.' {
			return 1, collapseSpaces(trimmed), false, true
		}
	}

	return 0, "", false, false
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func buildHeadinglessPreview(secNo int, text string) string {
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "![") || strings.HasPrefix(t, "```") {
			continue
		}
		t = collapseSpaces(t)
		runes := []rune(t)
		if len(runes) > 26 {
			t = strings.TrimSpace(string(runes[:26])) + "…"
		}
		return fmt.Sprintf("第 %d 段 · %s", secNo, t)
	}
	return fmt.Sprintf("正文 (%d)", secNo)
}

func buildHeadingPath(stack [7]string, level int) string {
	var parts []string
	for i := 1; i <= level; i++ {
		if stack[i] != "" {
			parts = append(parts, stack[i])
		}
	}
	if len(parts) == 0 {
		return "正文"
	}
	return strings.Join(parts, " > ")
}

func splitOversizedSection(rs rawSection, maxRunes int) []rawSection {
	full := strings.TrimSpace(strings.Join(rs.lines, "\n"))
	if utf8.RuneCountInString(full) <= maxRunes {
		return []rawSection{rs}
	}

	var parts []rawSection
	var curLines []string
	curRunes := 0
	curStart := rs.startLine
	inFence := false
	fenceMarker := ""
	var activeTableHeader []string
	inTable := false

	flush := func(endLine int) {
		if strings.TrimSpace(strings.Join(curLines, "\n")) == "" {
			curLines = nil
			curRunes = 0
			return
		}
		parts = append(parts, rawSection{
			heading:   rs.heading,
			level:     rs.level,
			startLine: curStart,
			endLine:   endLine,
			lines:     append([]string(nil), curLines...),
		})
		curLines = nil
		curRunes = 0
	}

	for i, line := range rs.lines {
		lineNo := rs.startLine + i
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if strings.HasPrefix(trimmed, fenceMarker) {
				inFence = false
				fenceMarker = ""
			}
		}

		// Track active GFM table headers so continuation chunks preserve column names.
		isTableHeaderLine := false
		isTableSepLine := false
		if !inFence {
			if i+1 < len(rs.lines) && isMarkdownTableRow(trimmed) && isMarkdownTableSep(strings.TrimSpace(rs.lines[i+1])) {
				activeTableHeader = []string{line, rs.lines[i+1]}
				inTable = true
				isTableHeaderLine = true
			} else if inTable && isMarkdownTableSep(trimmed) {
				isTableSepLine = true
			} else if inTable && !isMarkdownTableRow(trimmed) {
				inTable = false
				activeTableHeader = nil
			}
		}

		lineRunes := utf8.RuneCountInString(line) + 1

		// Fallback for single unbroken giant lines (e.g. unformatted TXT/PDF paragraphs).
		if !inFence && !inTable && lineRunes > maxRunes {
			flush(lineNo - 1)
			for _, sub := range splitLongLineBySentence(line, maxRunes) {
				parts = append(parts, rawSection{
					heading:   rs.heading,
					level:     rs.level,
					startLine: lineNo,
					endLine:   lineNo,
					lines:     []string{sub},
				})
			}
			curStart = lineNo + 1
			continue
		}

		// Prefer splitting at blank line boundaries or between table data rows when approaching limit.
		if !inFence && !isTableHeaderLine && !isTableSepLine && curRunes > 0 && curRunes+lineRunes > maxRunes {
			if trimmed == "" || curRunes >= maxRunes*8/10 || inTable {
				// Avoid creating an orphan header-only chunk when splitting a table.
				if !(inTable && len(curLines) <= 2) {
					flush(lineNo - 1)
					curStart = lineNo
					if inTable && len(activeTableHeader) == 2 {
						curLines = append(curLines, activeTableHeader[0], activeTableHeader[1])
						curRunes = utf8.RuneCountInString(activeTableHeader[0]) + utf8.RuneCountInString(activeTableHeader[1]) + 2
					}
				}
			}
		}
		if len(curLines) == 0 {
			curStart = lineNo
		}
		curLines = append(curLines, line)
		curRunes += lineRunes
	}
	flush(rs.endLine)

	if len(parts) == 0 {
		return []rawSection{rs}
	}
	return parts
}

func isMarkdownTableRow(trimmed string) bool {
	return len(trimmed) >= 3 && strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|")
}

func isMarkdownTableSep(trimmed string) bool {
	if !isMarkdownTableRow(trimmed) {
		return false
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "|"), "|")
	cells := strings.Split(inner, "|")
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		if !reTableSepCell.MatchString(c) {
			return false
		}
	}
	return true
}

// splitLongLineBySentence breaks an oversized single line cleanly on sentence punctuation
// before falling back to hard rune boundaries.
func splitLongLineBySentence(line string, maxRunes int) []string {
	runes := []rune(strings.TrimSpace(line))
	if len(runes) <= maxRunes {
		return []string{line}
	}
	var out []string
	start := 0
	for start < len(runes) {
		end := start + maxRunes
		if end >= len(runes) {
			chunk := strings.TrimSpace(string(runes[start:]))
			if chunk != "" {
				out = append(out, chunk)
			}
			break
		}
		// Search backward within the last 30% of the window for a clean sentence boundary.
		cut := end
		minCut := start + maxRunes*7/10
		for j := end; j > minCut; j-- {
			r := runes[j-1]
			if r == '。' || r == '！' || r == '？' || r == '.' || r == '!' || r == '?' || r == '；' || r == ';' {
				cut = j
				break
			}
		}
		chunk := strings.TrimSpace(string(runes[start:cut]))
		if chunk != "" {
			out = append(out, chunk)
		}
		start = cut
	}
	return out
}
