package bench

import (
	"testing"

	"payabase/eval/trace"
)

func TestEvaluateCaseAndMetrics(t *testing.T) {
	citations := []trace.Citation{{
		Marker: "S1", DocTitle: "制度.md", SectionNo: 4, StartLine: 24, EndLine: 27, Snippet: "须提供诊断证明和休假建议单",
	}}
	spans := trace.NewSpans()
	trace.SetSpan(spans, trace.SpanScope, 2, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanFTS, 12, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanRead, 5, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanLLM, 800, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanCiteCheck, 1, trace.SpanStatusOK, "")

	answerCase := EvalCase{
		ID: "c1", Code: "#01", Type: "Fact", Question: "材料？",
		ExpectedSections: []ExpectedSection{{DocTitle: "制度.md", SectionNo: 4}},
		RequiredFacts: []string{"诊断证明", "休假建议单"}, ExpectedBehavior: "answer",
	}
	badCase := EvalCase{
		ID: "c2", Code: "#02", Type: "Trap", Question: "未提及的罚款？",
		ExpectedBehavior: "refuse",
	}
	good := EvaluateCase(answerCase, CaseRunOutput{
		Answer: "须提供诊断证明和休假建议单 [S1]。", Citations: citations, Evidence: citations,
		Spans: spans, TotalMS: 820, TTFTMS: 300, InputTokens: 100, OutputTokens: 20, TotalTokens: 120,
		LLMCalls: 1, UsageReported: true,
	})
	if !good.Passed || good.Status != "PASS" || len(good.RequiredFacts) != 2 || !good.ExpectedSections[0].Retrieved {
		t.Fatalf("answer case should pass: %+v", good)
	}
	bad := EvaluateCase(badCase, CaseRunOutput{
		Answer: "海外税务罚款大概是 5%。", Spans: spans, TotalMS: 500,
	})
	if bad.Passed || bad.Status != "FAIL" || len(bad.Issues) == 0 {
		t.Fatalf("trap case should fail: %+v", bad)
	}
	m := ComputeMetrics([]RunItem{good, bad})
	if m.TotalN != 2 || m.PassedN != 1 || m.PassRate != 50 || m.FactCoverage != 66.7 {
		t.Errorf("unexpected pass/fact metrics: %+v", m)
	}
	if m.Grounded != 100 || m.HitRate != 100 || m.FTSMS != 12 {
		t.Errorf("unexpected grounded/hit/fts metrics: %+v", m)
	}
}
