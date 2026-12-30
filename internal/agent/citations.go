package agent

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"payabase/internal/db"
)

var markerRe = regexp.MustCompile(`\[S(\d{1,3})\]`)

// CitationRegistry assigns stable, deduplicated [Sn] markers keyed by (doc_id, section_no).
// Shared by both tool returns and Fast Path full-text injection so citation numbers never drift.
type CitationRegistry struct {
	keyToMarker map[string]string
	byMarker    map[string]db.Citation
	nextNum     int
}

func NewCitationRegistry() *CitationRegistry {
	return &CitationRegistry{
		keyToMarker: make(map[string]string),
		byMarker:    make(map[string]db.Citation),
		nextNum:     1,
	}
}

// Register returns the existing marker for (docID, sectionNo) or allocates a new Sn marker.
func (r *CitationRegistry) Register(
	docID string,
	docTitle string,
	sectionNo int,
	heading string,
	startLine int,
	endLine int,
	content string,
) string {
	key := fmt.Sprintf("%s:%d", docID, sectionNo)
	if marker, exists := r.keyToMarker[key]; exists {
		return marker
	}

	marker := fmt.Sprintf("S%d", r.nextNum)
	r.nextNum++

	r.keyToMarker[key] = marker
	r.byMarker[marker] = db.Citation{
		Marker:    marker,
		DocID:     docID,
		DocTitle:  docTitle,
		SectionNo: sectionNo,
		Heading:   heading,
		StartLine: startLine,
		EndLine:   endLine,
		Snippet:   trimRunes(strings.TrimSpace(content), 220),
	}
	return marker
}

// FormatEvidenceHeader renders the standardized "[Sn] 《Title》 > Heading" prefix
// prepended to tool/Fast-Path evidence blocks so the LLM copies markers verbatim.
func FormatEvidenceHeader(marker, docTitle, heading string) string {
	heading = strings.TrimSpace(heading)
	if heading == "" || heading == "正文" {
		return fmt.Sprintf("[%s] 《%s》", marker, docTitle)
	}
	return fmt.Sprintf("[%s] 《%s》 > %s", marker, docTitle, heading)
}

// ExtractUsed scans answer for [Sn] markers and returns only registered citations
// actually cited in the answer, sorted by marker number. Unregistered/hallucinated
// markers are automatically ignored.
func (r *CitationRegistry) ExtractUsed(answer string) []db.Citation {
	if len(r.byMarker) == 0 || answer == "" {
		return []db.Citation{}
	}
	matches := markerRe.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		return []db.Citation{}
	}

	seen := make(map[int]struct{})
	var nums []int
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil || n <= 0 {
			continue
		}
		marker := fmt.Sprintf("S%d", n)
		if _, exists := r.byMarker[marker]; !exists {
			continue
		}
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		nums = append(nums, n)
	}
	sort.Ints(nums)

	out := make([]db.Citation, 0, len(nums))
	for _, n := range nums {
		out = append(out, r.byMarker[fmt.Sprintf("S%d", n)])
	}
	return out
}

// CountUnregistered returns the number of distinct [Sn] markers in answer that
// do not correspond to any registered evidence. ExtractUsed silently drops
// these; traces keep the count so users can see hallucinated citations.
func (r *CitationRegistry) CountUnregistered(answer string) int {
	if answer == "" {
		return 0
	}
	matches := markerRe.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		return 0
	}
	seen := make(map[string]struct{})
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		marker := "S" + m[1]
		if _, ok := r.byMarker[marker]; ok {
			continue
		}
		seen[marker] = struct{}{}
	}
	return len(seen)
}

// All returns every registered evidence item sorted by marker number.
func (r *CitationRegistry) All() []db.Citation {
	if len(r.byMarker) == 0 {
		return []db.Citation{}
	}
	type item struct {
		num int
		c   db.Citation
	}
	items := make([]item, 0, len(r.byMarker))
	for marker, c := range r.byMarker {
		n, err := strconv.Atoi(strings.TrimPrefix(marker, "S"))
		if err != nil {
			continue
		}
		items = append(items, item{num: n, c: c})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
	out := make([]db.Citation, len(items))
	for i := range items {
		out[i] = items[i].c
	}
	return out
}

func trimRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
