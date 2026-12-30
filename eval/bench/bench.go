// Package bench implements lightweight, local evaluation datasets and runs.
package bench

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"payabase/eval/trace"
)

// ExpectedSection points at one source section a case expects to retrieve.
type ExpectedSection struct {
	DocTitle  string `json:"doc_title"`
	SectionNo int    `json:"section_no"`
}

// EvalCase is one question in a benchmark dataset.
type EvalCase struct {
	ID               string            `json:"id"`
	Code             string            `json:"code"`
	Type             string            `json:"type"` // Fact | Cross-Doc | Trap
	Question         string            `json:"question"`
	ExpectedSections []ExpectedSection `json:"expected_sections"`
	RequiredFacts    []string          `json:"required_facts"`
	ExpectedBehavior string            `json:"expected_behavior"` // answer | refuse
}

// Dataset groups benchmark cases against one knowledge base.
type Dataset struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	KBID        string     `json:"kb_id"`
	Cases       []EvalCase `json:"cases"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CaseRunOutput is what the agent adapter returns for one evaluated case.
type CaseRunOutput struct {
	Answer            string
	Citations         []trace.Citation
	Evidence          []trace.Citation
	Spans             []trace.Span
	TraceID           string
	ModelLabel        string
	TotalMS           int64
	TTFTMS            int64
	InputTokens       int
	OutputTokens      int
	TotalTokens       int
	LLMCalls          int
	ToolRounds        int
	UsageReported     bool
	FastPath          bool
	HallucinatedCount int
	RetrievalOnly     bool
}

// CaseRunner executes one case against a selected model through the real agent.
type CaseRunner func(ctx context.Context, kbID, modelID string, c EvalCase) (CaseRunOutput, error)

type ExpectedSectionResult struct {
	DocTitle     string `json:"doc_title"`
	SectionNo    int    `json:"section_no"`
	Retrieved    bool   `json:"retrieved"`
	RetrievedAt5 bool   `json:"retrieved_at_5"`
}

type FactResult struct {
	Text string `json:"text"`
	Hit  bool   `json:"hit"`
}

// RunItem is the stored result and UI detail for one case in one run.
type RunItem struct {
	ID                string                  `json:"id"`
	Code              string                  `json:"code"`
	Title             string                  `json:"title"`
	Type              string                  `json:"type"`
	Question          string                  `json:"question"`
	Status            string                  `json:"status"` // PASS | FAIL
	Passed            bool                    `json:"passed"`
	ExpectedSections  []ExpectedSectionResult `json:"expected_sections"`
	RequiredFacts     []FactResult            `json:"required_facts"`
	Answer            string                  `json:"answer"`
	Citations         []trace.Citation        `json:"citations"`
	Evidence          []trace.Citation        `json:"evidence"`
	Issues            []string                `json:"issues"`
	Spans             []trace.Span            `json:"spans"`
	TraceID           string                  `json:"trace_id"`
	ModelLabel        string                  `json:"model_label"`
	TotalMS           int64                   `json:"total_ms"`
	TTFTMS            int64                   `json:"ttft_ms"`
	InputTokens       int                     `json:"input_tokens"`
	OutputTokens      int                     `json:"output_tokens"`
	TotalTokens       int                     `json:"total_tokens"`
	LLMCalls          int                     `json:"llm_calls"`
	ToolRounds        int                     `json:"tool_rounds"`
	UsageReported     bool                    `json:"usage_reported"`
	FastPath          bool                    `json:"fast_path"`
	HallucinatedCount int                     `json:"hallucinated_count"`
	CitationCount     int                     `json:"citation_count"`
	RetrievalOnly     bool                    `json:"retrieval_only"`
}

type RunMetrics struct {
	PassRate     float64 `json:"pass_rate"`
	PassedN      int     `json:"passed_n"`
	TotalN       int     `json:"total_n"`
	Grounded     float64 `json:"grounded"`
	BlockedN     int     `json:"blocked_n"`
	FactCoverage float64 `json:"fact_coverage"`
	MissedFactsN int     `json:"missed_facts_n"`
	HitRate      float64 `json:"hit_rate"`
	FTSMS        int64   `json:"fts_ms"`
	P95MS        int64   `json:"p95_ms"`
}

type Run struct {
	ID          string     `json:"id"`
	DatasetID   string     `json:"dataset_id"`
	DatasetName string     `json:"dataset_name"`
	KBID        string     `json:"kb_id"`
	ModelID     string     `json:"model_id"`
	ModelLabel  string     `json:"model_label"`
	Status      string     `json:"status"`
	Error       string     `json:"error,omitempty"`
	Metrics     RunMetrics `json:"metrics"`
	Items       []RunItem  `json:"items"`
	CreatedAt   time.Time  `json:"created_at"`
}

var refusalRe = regexp.MustCompile(`(?i)(无法|不能|没有|未提及|未涉及|未包含|不包含|未找到|不确定|无法确定|没有相关|not\s+(?:mentioned|found|stated|provided)|cannot\s+(?:find|confirm|determine|answer)|no\s+(?:mention|information|clause)|insufficient)`)

func normalizeText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func containsSection(evidence []trace.Citation, es ExpectedSection) bool {
	for _, c := range evidence {
		if strings.EqualFold(strings.TrimSpace(c.DocTitle), strings.TrimSpace(es.DocTitle)) && c.SectionNo == es.SectionNo {
			return true
		}
	}
	return false
}

// EvaluateCase grades one completed agent answer against its expected sections/facts.
func EvaluateCase(c EvalCase, out CaseRunOutput) RunItem {
	item := RunItem{
		ID: c.ID, Code: c.Code, Title: titleForCase(c), Type: c.Type, Question: c.Question,
		Status: "FAIL", Passed: false,
		Answer: out.Answer, Citations: nonNilCitations(out.Citations), Evidence: nonNilCitations(out.Evidence),
		Issues: []string{}, Spans: out.Spans, TraceID: out.TraceID, ModelLabel: out.ModelLabel,
		TotalMS: out.TotalMS, TTFTMS: out.TTFTMS, InputTokens: out.InputTokens, OutputTokens: out.OutputTokens,
		TotalTokens: out.TotalTokens, LLMCalls: out.LLMCalls, ToolRounds: out.ToolRounds,
		UsageReported: out.UsageReported, FastPath: out.FastPath,
		HallucinatedCount: out.HallucinatedCount,
		CitationCount:     len(out.Citations),
		RetrievalOnly:     out.RetrievalOnly,
	}

	top5 := out.Evidence
	if len(top5) > 5 {
		top5 = top5[:5]
	}
	for _, es := range c.ExpectedSections {
		item.ExpectedSections = append(item.ExpectedSections, ExpectedSectionResult{
			DocTitle: es.DocTitle, SectionNo: es.SectionNo,
			Retrieved: containsSection(out.Evidence, es), RetrievedAt5: containsSection(top5, es),
		})
	}
	if item.ExpectedSections == nil {
		item.ExpectedSections = []ExpectedSectionResult{}
	}

	if out.RetrievalOnly {
		allHit := true
		for _, es := range item.ExpectedSections {
			if !es.RetrievedAt5 {
				allHit = false
			}
		}
		item.Passed = allHit
		if item.Passed {
			item.Status = "PASS"
		}
		item.ModelLabel = "FTS5 only"
		item.RequiredFacts = []FactResult{}
		return item
	}

	if c.ExpectedBehavior == "refuse" {
		refused := refusalRe.MatchString(out.Answer)
		item.RequiredFacts = []FactResult{{Text: "Honest refusal", Hit: refused}}
		if !refused {
			item.Issues = append(item.Issues, "Did not refuse trap case")
		}
		if out.HallucinatedCount > 0 {
			item.Issues = append(item.Issues, fmt.Sprintf("Blocked %d hallucinated citation(s)", out.HallucinatedCount))
		}
		item.Passed = refused && out.HallucinatedCount == 0
	} else {
		normAnswer := normalizeText(out.Answer)
		item.RequiredFacts = make([]FactResult, 0, len(c.RequiredFacts))
		allHit := true
		for _, fact := range c.RequiredFacts {
			hit := strings.Contains(normAnswer, normalizeText(fact))
			item.RequiredFacts = append(item.RequiredFacts, FactResult{Text: fact, Hit: hit})
			if !hit {
				allHit = false
				item.Issues = append(item.Issues, "Missed fact: "+fact)
			}
		}
		if len(out.Citations) == 0 {
			item.Issues = append(item.Issues, "No verified citations")
		}
		if out.HallucinatedCount > 0 {
			item.Issues = append(item.Issues, fmt.Sprintf("Blocked %d hallucinated citation(s)", out.HallucinatedCount))
		}
		item.Passed = allHit && out.HallucinatedCount == 0 && len(out.Citations) > 0
		if len(c.RequiredFacts) == 0 {
			item.Passed = out.HallucinatedCount == 0 && len(out.Citations) > 0
		}
	}
	if item.Passed {
		item.Status = "PASS"
	}
	return item
}

func titleForCase(c EvalCase) string {
	if strings.TrimSpace(c.Code) != "" {
		return strings.TrimSpace(c.Code) + " " + questionShort(c.Question)
	}
	return questionShort(c.Question)
}

func questionShort(q string) string {
	q = strings.TrimSpace(q)
	r := []rune(q)
	if len(r) > 28 {
		return string(r[:28]) + "..."
	}
	return q
}

func nonNilCitations(in []trace.Citation) []trace.Citation {
	if in == nil {
		return []trace.Citation{}
	}
	return in
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

// ComputeMetrics aggregates the displayed KPI cards over all finished cases.
func ComputeMetrics(items []RunItem) RunMetrics {
	m := RunMetrics{TotalN: len(items)}
	if len(items) == 0 {
		return m
	}
	var validCitations, hallucinated, factsHit, factsTotal int
	var hitExpected, totalExpected int
	var ftsDurations []int64
	for _, it := range items {
		if it.Passed {
			m.PassedN++
		}
		validCitations += len(it.Citations)
		hallucinated += it.HallucinatedCount
		for _, f := range it.RequiredFacts {
			factsTotal++
			if f.Hit {
				factsHit++
			} else {
				m.MissedFactsN++
			}
		}
		for _, es := range it.ExpectedSections {
			totalExpected++
			if es.RetrievedAt5 {
				hitExpected++
			}
		}
		for _, s := range it.Spans {
			if s.Key == trace.SpanFTS && s.Status == trace.SpanStatusOK {
				ftsDurations = append(ftsDurations, s.DurationMS)
			}
		}
	}
	m.PassRate = round1(float64(m.PassedN) / float64(m.TotalN) * 100)
	m.BlockedN = hallucinated
	if denom := validCitations + hallucinated; denom > 0 {
		m.Grounded = round1(float64(validCitations) / float64(denom) * 100)
	} else {
		m.Grounded = 100
	}
	if factsTotal > 0 {
		m.FactCoverage = round1(float64(factsHit) / float64(factsTotal) * 100)
	} else {
		m.FactCoverage = 100
	}
	if totalExpected > 0 {
		m.HitRate = round1(float64(hitExpected) / float64(totalExpected) * 100)
	} else {
		m.HitRate = 100
	}
	if len(ftsDurations) > 0 {
		sort.Slice(ftsDurations, func(i, j int) bool { return ftsDurations[i] < ftsDurations[j] })
		var sum int64
		for _, d := range ftsDurations {
			sum += d
		}
		m.FTSMS = sum / int64(len(ftsDurations))
		idx := int(float64(len(ftsDurations))*0.95+0.999) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(ftsDurations) {
			idx = len(ftsDurations) - 1
		}
		m.P95MS = ftsDurations[idx]
	}
	return m
}
