package db

import (
	"strings"
	"unicode"
)

// TokenizeForIndex converts raw text into space-separated index tokens suited for
// SQLite FTS5 unicode61:
//   - CJK runs of length >= 2 emit overlapping bigrams (e.g. "报销流程" -> "报销 销流 流程")
//     so any 2+ char Chinese substring matches accurately without external dictionaries or CGO.
//   - Single-character CJK runs emit the single rune.
//   - ASCII/Latin/digit/code identifiers preserve lowercase tokens and also emit
//     sub-parts split on '-', '_', '.', '/' (e.g. "v2.1.0" -> "v2.1.0 v2 1 0").
func TokenizeForIndex(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var out []string
	runes := []rune(text)
	n := len(runes)

	for i := 0; i < n; {
		r := runes[i]
		if isCJK(r) {
			j := i
			for j < n && isCJK(runes[j]) {
				j++
			}
			out = append(out, cjkTokens(runes[i:j])...)
			i = j
			continue
		}
		if isWordRune(r) {
			j := i
			for j < n && isCompoundWordRune(runes[j]) {
				j++
			}
			raw := strings.ToLower(strings.Trim(string(runes[i:j]), "-_./"))
			if raw != "" {
				out = append(out, raw)
				parts := splitCompound(raw)
				if len(parts) > 1 {
					for _, p := range parts {
						if p != "" && p != raw {
							out = append(out, p)
						}
					}
				}
			}
			i = j
			continue
		}
		i++
	}
	return strings.Join(out, " ")
}

// queryGroup represents one semantic phrase/token cluster extracted from a user query.
type queryGroup struct {
	raw    string   // original text for snippet highlighting & INSTR fallback
	tokens []string // ordered index tokens (phrase-matched for CJK >= 3 chars)
	isCJK  bool
}

var zhStopWords = map[string]struct{}{
	"的": {}, "了": {}, "是": {}, "在": {}, "和": {}, "与": {}, "吗": {}, "呢": {}, "啊": {},
	"什么": {}, "怎么": {}, "如何": {}, "多少": {}, "哪些": {}, "请问": {}, "一下": {}, "可以": {},
	"有没有": {}, "是否": {}, "关于": {}, "帮我": {}, "查一下": {}, "查询": {},
}

// extractQueryGroups splits a search query into FTS5-safe semantic groups.
func extractQueryGroups(query string) []queryGroup {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}

	// Replace common Chinese question particles with spaces so natural-language
	// queries break into cleaner keyword chunks.
	cleaned := query
	for _, sep := range []string{"的", "吗", "呢", "？", "?", "，", ",", "。", "、", "：", ":", "（", "）", "(", ")", "《", "》", "\"", "'"} {
		cleaned = strings.ReplaceAll(cleaned, sep, " ")
	}
	for sw := range zhStopWords {
		if len([]rune(sw)) >= 2 {
			cleaned = strings.ReplaceAll(cleaned, sw, " ")
		}
	}

	var groups []queryGroup
	seen := make(map[string]struct{})

	appendFrom := func(input string) {
		runes := []rune(input)
		n := len(runes)
		for i := 0; i < n; {
			r := runes[i]
			if isCJK(r) {
				j := i
				for j < n && isCJK(runes[j]) {
					j++
				}
				span := string(runes[i:j])
				if _, stop := zhStopWords[span]; !stop {
					if _, dup := seen[span]; !dup {
						seen[span] = struct{}{}
						groups = append(groups, queryGroup{
							raw:    span,
							tokens: cjkTokens(runes[i:j]),
							isCJK:  true,
						})
					}
				}
				i = j
				continue
			}
			if isWordRune(r) {
				j := i
				for j < n && isCompoundWordRune(runes[j]) {
					j++
				}
				raw := strings.ToLower(strings.Trim(string(runes[i:j]), "-_./"))
				if raw != "" {
					if _, dup := seen[raw]; !dup {
						seen[raw] = struct{}{}
						groups = append(groups, queryGroup{
							raw:    raw,
							tokens: []string{raw},
							isCJK:  false,
						})
					}
				}
				i = j
				continue
			}
			i++
		}
	}

	appendFrom(cleaned)
	// If stopword stripping cleared everything (e.g. user literally searched "什么"), fall back to raw query.
	if len(groups) == 0 {
		appendFrom(query)
	}
	return groups
}

func cjkTokens(runes []rune) []string {
	if len(runes) == 0 {
		return nil
	}
	if len(runes) == 1 {
		return []string{string(runes)}
	}
	tokens := make([]string, 0, len(runes)-1)
	for i := 0; i < len(runes)-1; i++ {
		tokens = append(tokens, string(runes[i:i+2]))
	}
	return tokens
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isCompoundWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' || r == '/'
}

func splitCompound(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '/'
	})
}

func quoteFTS(tok string) string {
	return `"` + strings.ReplaceAll(tok, `"`, `""`) + `"`
}
