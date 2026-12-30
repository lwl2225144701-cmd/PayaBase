package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"payabase/eval/bench"
	"payabase/eval/trace"
	"payabase/internal/agent"
)

// runEvalCase adapts the real agent runner to the eval/bench module. All
// evaluation logic and storage live under eval/; this is only the minimum
// server-side wiring needed to resolve a model and invoke the existing agent.
func (s *Server) runEvalCase(ctx context.Context, kbID, modelID string, c bench.EvalCase) (bench.CaseRunOutput, error) {
	modelCfg, err := s.resolveModelConfig(ctx, modelID)
	if err != nil {
		return bench.CaseRunOutput{}, err
	}
	modelCfg.SessionID = "eval_" + c.ID
	modelLabel := modelCfg.ModelName
	if strings.TrimSpace(modelID) != "" {
		if m, getErr := s.store.GetModel(ctx, modelID); getErr == nil {
			modelLabel = m.Label
		}
	} else if m, getErr := s.store.GetDefaultModel(ctx); getErr == nil {
		modelLabel = m.Label
	}

	res, err := s.agent.Run(ctx, agent.RunRequest{
		KBID:           kbID,
		ModelCfg:       modelCfg,
		UserQuery:      c.Question,
		ModelLabel:     modelLabel,
		ConversationID: "eval",
		SkipTrace:      true,
	}, nil)
	if err != nil {
		return bench.CaseRunOutput{ModelLabel: modelLabel}, err
	}
	out := bench.CaseRunOutput{Answer: res.Answer, ModelLabel: modelLabel}
	// Agent.RunResult currently exposes db.Citation; the trace carries the
	// public evidence/citation copies used by the bench module.
	if res.Trace != nil {
		out.TraceID = res.Trace.ID
		out.TotalMS = res.Trace.TotalMS
		out.TTFTMS = res.Trace.TTFTMS
		out.InputTokens = res.Trace.InputTokens
		out.OutputTokens = res.Trace.OutputTokens
		out.TotalTokens = res.Trace.TotalTokens
		out.LLMCalls = res.Trace.LLMCalls
		out.ToolRounds = res.Trace.ToolRounds
		out.UsageReported = res.Trace.UsageReported
		out.FastPath = res.Trace.FastPath
		out.HallucinatedCount = res.Trace.HallucinatedCitationCount
		out.Spans = res.Trace.Spans
		out.Citations = res.Trace.Citations
		out.Evidence = res.Trace.Evidence
	}
	return out, nil
}

// runEvalRetrieval executes the token-free L1 layer: real SQLite FTS5 query
// plus expected-section hit checking, with no model call.
func (s *Server) runEvalRetrieval(ctx context.Context, kbID string, c bench.EvalCase) (bench.CaseRunOutput, error) {
	start := time.Now()
	hits, err := s.store.SearchSectionsScoped(ctx, kbID, nil, c.Question, 5)
	if err != nil {
		return bench.CaseRunOutput{}, err
	}
	durMS := time.Since(start).Milliseconds()
	evidence := make([]trace.Citation, 0, len(hits))
	for i, h := range hits {
		evidence = append(evidence, trace.Citation{
			Marker: fmt.Sprintf("S%d", i+1), DocID: h.DocID, DocTitle: h.DocTitle,
			SectionNo: h.SectionNo, Heading: h.Heading, StartLine: h.StartLine, EndLine: h.EndLine,
			Snippet: h.Snippet,
		})
	}
	spans := trace.NewSpans()
	trace.SetSpan(spans, trace.SpanScope, 0, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanFTS, durMS, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanRead, 0, trace.SpanStatusOK, "")
	trace.SetSpan(spans, trace.SpanLLM, 0, trace.SpanStatusSkipped, "仅 L1 检索，不调用模型")
	trace.SetSpan(spans, trace.SpanCiteCheck, 0, trace.SpanStatusSkipped, "")
	return bench.CaseRunOutput{
		Answer:        "仅执行 L1 FTS5 检索评测，不调用模型。",
		Evidence:      evidence,
		Spans:         spans,
		ModelLabel:    "FTS5 only",
		TotalMS:       durMS,
		RetrievalOnly: true,
	}, nil
}
