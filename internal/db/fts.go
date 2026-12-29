package db

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SearchSections performs Chinese/English full-text BM25 search scoped to a KB
// (and optionally a single document).
func (s *Store) SearchSections(
	ctx context.Context,
	kbID string,
	docID string,
	query string,
	limit int,
) ([]SearchHit, error) {
	var docIDs []string
	if strings.TrimSpace(docID) != "" {
		docIDs = []string{strings.TrimSpace(docID)}
	}
	return s.SearchSectionsScoped(ctx, kbID, docIDs, query, limit)
}

// SearchSectionsScoped performs Chinese/English full-text BM25 search scoped to a KB
// and optionally restricted to an explicit set of document IDs.
//
// Strategy:
//  1. Strict FTS5 query (phrase-level per semantic span, AND across spans).
//  2. If fewer than limit hits, broaden to OR across tokens (ranked by BM25).
//  3. For 1-char CJK queries or remaining exact-substring gaps, supplement via
//     SQLite INSTR so single Chinese characters and exact symbols still match.
func (s *Store) SearchSectionsScoped(
	ctx context.Context,
	kbID string,
	docIDs []string,
	query string,
	limit int,
) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 8
	}
	if limit > 50 {
		limit = 50
	}

	cleanDocIDs := dedupeNonEmptyStrings(docIDs)

	groups := extractQueryGroups(query)
	highlightTerms := make([]string, 0, len(groups)+1)
	highlightTerms = append(highlightTerms, query)
	for _, g := range groups {
		highlightTerms = append(highlightTerms, g.raw)
	}

	seen := make(map[int64]struct{})
	hits := make([]SearchHit, 0, limit)

	appendUnique := func(batch []SearchHit) {
		for _, h := range batch {
			if _, ok := seen[h.SectionID]; ok {
				continue
			}
			seen[h.SectionID] = struct{}{}
			hits = append(hits, h)
			if len(hits) >= limit {
				return
			}
		}
	}

	// Single-char CJK query: bigrams don't cover single chars inside multi-char words,
	// so run exact INSTR directly alongside FTS5.
	isSingleCJK := len(groups) == 1 && groups[0].isCJK && utf8.RuneCountInString(groups[0].raw) == 1

	if !isSingleCJK && len(groups) > 0 {
		// Pass 1: Strict AND across semantic groups (with phrase match inside each CJK group).
		strictExpr := buildFTSExpression(groups, true)
		if strictExpr != "" {
			batch, err := s.runFTSQuery(ctx, kbID, cleanDocIDs, strictExpr, highlightTerms, limit)
			if err != nil {
				return nil, err
			}
			appendUnique(batch)
		}

		// Pass 2: Broaden to OR across all tokens if strict pass returned fewer than limit.
		if len(hits) < limit {
			broadExpr := buildFTSExpression(groups, false)
			if broadExpr != "" && broadExpr != strictExpr {
				batch, err := s.runFTSQuery(ctx, kbID, cleanDocIDs, broadExpr, highlightTerms, limit)
				if err != nil {
					return nil, err
				}
				appendUnique(batch)
			}
		}
	}

	// Pass 3: Exact substring fallback (essential for 1-char CJK or punctuation/code tokens).
	if len(hits) < limit {
		terms := []string{query}
		if len(groups) > 0 {
			for _, g := range groups {
				if g.raw != query {
					terms = append(terms, g.raw)
				}
			}
		}
		batch, err := s.runInstrFallback(ctx, kbID, cleanDocIDs, terms, highlightTerms, limit-len(hits))
		if err != nil {
			return nil, err
		}
		appendUnique(batch)
	}

	return hits, nil
}

func dedupeNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func appendDocIDFilter(b *strings.Builder, args *[]any, docIDs []string) {
	if len(docIDs) == 0 {
		return
	}
	if len(docIDs) == 1 {
		b.WriteString(" AND s.doc_id = ?")
		*args = append(*args, docIDs[0])
		return
	}
	b.WriteString(" AND s.doc_id IN (")
	for i, id := range docIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('?')
		*args = append(*args, id)
	}
	b.WriteByte(')')
}

func buildFTSExpression(groups []queryGroup, strict bool) string {
	if strict {
		parts := make([]string, 0, len(groups))
		for _, g := range groups {
			if len(g.tokens) == 0 {
				continue
			}
			if len(g.tokens) == 1 {
				parts = append(parts, quoteFTS(g.tokens[0]))
			} else {
				// Contiguous bigram phrase guarantees exact CJK substring match.
				escaped := make([]string, len(g.tokens))
				for i, t := range g.tokens {
					escaped[i] = strings.ReplaceAll(t, `"`, `""`)
				}
				parts = append(parts, `"`+strings.Join(escaped, " ")+`"`)
			}
		}
		return strings.Join(parts, " AND ")
	}

	var orTokens []string
	seen := make(map[string]struct{})
	for _, g := range groups {
		for _, t := range g.tokens {
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			orTokens = append(orTokens, quoteFTS(t))
		}
	}
	return strings.Join(orTokens, " OR ")
}

func (s *Store) runFTSQuery(
	ctx context.Context,
	kbID string,
	docIDs []string,
	matchExpr string,
	highlightTerms []string,
	limit int,
) ([]SearchHit, error) {
	var b strings.Builder
	b.WriteString(`
		SELECT
			s.id,
			s.doc_id,
			d.title,
			s.kb_id,
			s.section_no,
			s.heading,
			s.start_line,
			s.end_line,
			s.content,
			-bm25(doc_sections_fts, 0, 0, 0, 3.0, 2.0, 1.0) AS score
		FROM doc_sections_fts f
		JOIN doc_sections s ON s.id = f.rowid
		JOIN documents d ON d.id = s.doc_id
		WHERE doc_sections_fts MATCH ?
	`)

	args := []any{matchExpr}
	if kbID != "" {
		b.WriteString(" AND s.kb_id = ?")
		args = append(args, kbID)
	}
	appendDocIDFilter(&b, &args, docIDs)
	b.WriteString(" ORDER BY score DESC, s.section_no ASC LIMIT ?")
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("fts5 search (%s): %w", matchExpr, err)
	}
	defer rows.Close()

	var results []SearchHit
	for rows.Next() {
		var h SearchHit
		var content string
		if err := rows.Scan(
			&h.SectionID,
			&h.DocID,
			&h.DocTitle,
			&h.KBID,
			&h.SectionNo,
			&h.Heading,
			&h.StartLine,
			&h.EndLine,
			&content,
			&h.Score,
		); err != nil {
			return nil, err
		}
		h.Snippet = buildSnippet(content, highlightTerms, 260)
		h.Content = content
		results = append(results, h)
	}
	return results, rows.Err()
}

func (s *Store) runInstrFallback(
	ctx context.Context,
	kbID string,
	docIDs []string,
	terms []string,
	highlightTerms []string,
	limit int,
) ([]SearchHit, error) {
	if limit <= 0 || len(terms) == 0 {
		return nil, nil
	}

	var b strings.Builder
	b.WriteString(`
		SELECT
			s.id,
			s.doc_id,
			d.title,
			s.kb_id,
			s.section_no,
			s.heading,
			s.start_line,
			s.end_line,
			s.content
		FROM doc_sections s
		JOIN documents d ON d.id = s.doc_id
		WHERE 1=1
	`)

	var args []any
	if kbID != "" {
		b.WriteString(" AND s.kb_id = ?")
		args = append(args, kbID)
	}
	appendDocIDFilter(&b, &args, docIDs)

	var conds []string
	for _, t := range terms {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		conds = append(conds, "(INSTR(LOWER(s.content), ?) > 0 OR INSTR(LOWER(s.heading), ?) > 0 OR INSTR(LOWER(d.title), ?) > 0)")
		args = append(args, t, t, t)
	}
	if len(conds) == 0 {
		return nil, nil
	}
	b.WriteString(" AND (" + strings.Join(conds, " OR ") + ")")
	b.WriteString(" ORDER BY s.section_no ASC LIMIT ?")
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("instr fallback search: %w", err)
	}
	defer rows.Close()

	var results []SearchHit
	for rows.Next() {
		var h SearchHit
		var content string
		if err := rows.Scan(
			&h.SectionID,
			&h.DocID,
			&h.DocTitle,
			&h.KBID,
			&h.SectionNo,
			&h.Heading,
			&h.StartLine,
			&h.EndLine,
			&content,
		); err != nil {
			return nil, err
		}
		h.Score = 0.5
		h.Snippet = buildSnippet(content, highlightTerms, 260)
		h.Content = content
		results = append(results, h)
	}
	return results, rows.Err()
}

// buildSnippet extracts a clean window of runes centered around the earliest matched term.
func buildSnippet(content string, terms []string, maxRunes int) string {
	clean := strings.TrimSpace(content)
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}

	lower := strings.ToLower(clean)
	bestByteIdx := -1
	for _, t := range terms {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if idx := strings.Index(lower, t); idx >= 0 {
			if bestByteIdx < 0 || idx < bestByteIdx {
				bestByteIdx = idx
			}
		}
	}

	startRune := 0
	if bestByteIdx > 0 {
		matchRune := utf8.RuneCountInString(lower[:bestByteIdx])
		startRune = matchRune - maxRunes/3
		if startRune < 0 {
			startRune = 0
		}
	}
	endRune := startRune + maxRunes
	if endRune > len(runes) {
		endRune = len(runes)
		startRune = max(0, endRune-maxRunes)
	}

	snippet := string(runes[startRune:endRune])
	if startRune > 0 {
		snippet = "..." + snippet
	}
	if endRune < len(runes) {
		snippet = snippet + "..."
	}
	return snippet
}
