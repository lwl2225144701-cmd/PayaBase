package parser

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"payabase/internal/db"
)

const defaultMaxSectionRunes = 4000

type rawSection struct {
	heading   string
	level     int
	startLine int
	endLine   int
	lines     []string
}

// sectionizeMarkdown splits Markdown/plain text along ATX headings (#..######)
// while respecting fenced code blocks, maintaining hierarchical heading paths
// (e.g. "差旅制度 > 住宿标准"), and cleanly splitting oversized sections along
// blank-line paragraph boundaries so read_section stays LLM-friendly.
func sectionizeMarkdown(content string, maxRunes int) []db.DocSection {
	if maxRunes <= 0 {
		maxRunes = defaultMaxSectionRunes
	}

	lines := strings.Split(content, "\n")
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

	hasBodyContent := func(rs rawSection) bool {
		if rs.level == 0 {
			return strings.TrimSpace(strings.Join(rs.lines, "\n")) != ""
		}
		if len(rs.lines) <= 1 {
			return false
		}
		return strings.TrimSpace(strings.Join(rs.lines[1:], "\n")) != ""
	}

	flushCurrent := func(endLine int, allowHeadingOnly bool) {
		text := strings.TrimSpace(strings.Join(current.lines, "\n"))
		if text == "" {
			return
		}
		if !allowHeadingOnly && !hasBodyContent(current) {
			return
		}
		current.endLine = endLine
		rawSections = append(rawSections, current)
	}

	for idx, line := range lines {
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
			continue
		}

		if !inFence {
			if lvl, title, ok := parseATXHeading(line); ok {
				if len(current.lines) > 0 {
					// If current is a bare container heading (e.g. "# Title" immediately
					// followed by "## Section"), skip emitting an empty stub section;
					// the parent title is already preserved in the heading breadcrumb.
					flushCurrent(lineNo-1, lvl <= current.level)
				}
				headingStack[lvl] = title
				for k := lvl + 1; k <= 6; k++ {
					headingStack[k] = ""
				}
				current = rawSection{
					heading:   buildHeadingPath(headingStack, lvl),
					level:     lvl,
					startLine: lineNo,
					lines:     []string{line},
				}
				continue
			}
		}

		current.lines = append(current.lines, line)
	}
	flushCurrent(len(lines), true)

	// Convert raw sections into final numbered DocSections, splitting oversized ones
	// smoothly on paragraph boundaries (without splitting inside fenced code blocks).
	var result []db.DocSection
	secNo := 0
	for _, rs := range rawSections {
		parts := splitOversizedSection(rs, maxRunes)
		for partIdx, part := range parts {
			secNo++
			heading := part.heading
			if len(parts) > 1 {
				heading = fmt.Sprintf("%s (%d/%d)", part.heading, partIdx+1, len(parts))
			}
			text := strings.TrimSpace(strings.Join(part.lines, "\n"))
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

		lineRunes := utf8.RuneCountInString(line) + 1
		// Prefer splitting at blank line boundaries when approaching limit (outside code fences).
		if !inFence && curRunes > 0 && curRunes+lineRunes > maxRunes {
			if trimmed == "" || curRunes >= maxRunes*8/10 {
				flush(lineNo - 1)
				curStart = lineNo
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
