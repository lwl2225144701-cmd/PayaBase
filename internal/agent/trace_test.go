package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"payabase/eval/trace"
	"payabase/internal/db"
	"payabase/internal/llm"
)

func TestAskTracePersistsMetricsAndCitations(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	kb := &db.KnowledgeBase{ID: "kb-trace", Name: "trace 测试库"}
	_ = store.CreateKB(ctx, kb)
	_ = store.CreateDocumentWithSections(ctx, &db.Document{
		ID: "d-trace", KBID: kb.ID, Title: "考勤制度.md", FileType: "md", FileSize: 80,
		FilePath: "/tmp/d-trace.md", ContentHash: "h-trace", ContentMD: "# 年假\n入职满一年可享受五天带薪年假。",
		Outline:   []db.OutlineItem{{SectionNo: 1, Heading: "年假", Level: 1}},
		CharCount: 18,
	}, []db.DocSection{{
		SectionNo: 1, Heading: "年假", Level: 1, StartLine: 1, EndLine: 2,
		Content: "# 年假\n入职满一年可享受五天带薪年假。", CharCount: 18,
	}})

	mock := &mockLLM{turns: []func([]llm.Message, []llm.ToolDef, llm.DeltaFunc) (*llm.ChatResult, error){
		func(_ []llm.Message, _ []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error) {
			ans := "入职满一年可享受五天带薪年假[S1]，这是编制外的[S99]。"
			_ = onDelta(ans)
			return &llm.ChatResult{
				Content: ans,
				Usage:   llm.Usage{PromptTokens: 100, CompletionTokens: 25, TotalTokens: 125, Reported: true},
				TTFTMS:  12,
			}, nil
		},
	}}

	res, err := NewRunner(store, mock).Run(ctx, RunRequest{
		KBID:           kb.ID,
		UserQuery:      "年假有几天？",
		ConversationID: "conv-trace",
		ModelLabel:     "测试模型",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.TraceID == "" {
		t.Fatal("expected trace id on RunResult")
	}
	saved, err := trace.NewStore(store.RawDB()).Get(ctx, res.TraceID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Kind != trace.KindAsk || saved.Status != trace.StatusOK || saved.KBID != kb.ID {
		t.Errorf("unexpected trace identity/status: %+v", saved)
	}
	if saved.ConversationID != "conv-trace" || saved.ModelLabel != "测试模型" || saved.Label != "年假有几天？" {
		t.Errorf("unexpected trace labels: %+v", saved)
	}
	if saved.LLMCalls != 1 || saved.UsageReported != true || saved.InputTokens != 100 || saved.OutputTokens != 25 || saved.TotalTokens != 125 {
		t.Errorf("unexpected trace usage: %+v", saved)
	}
	if saved.TTFTMS != 12 || !saved.FastPath || saved.CitationCount != 1 || saved.HallucinatedCitationCount != 1 {
		t.Errorf("unexpected trace metrics: %+v", saved)
	}
	if len(saved.Spans) != 5 {
		t.Fatalf("expected five spans, got %+v", saved.Spans)
	}
	if len(saved.Citations) != 1 || saved.Citations[0].Marker != "S1" || len(saved.Evidence) != 1 || saved.Evidence[0].Snippet == "" {
		t.Errorf("expected persisted citation/evidence details, got citations=%+v evidence=%+v", saved.Citations, saved.Evidence)
	}
	if saved.Spans[1].Key != trace.SpanFTS || saved.Spans[1].Status != trace.SpanStatusSkipped {
		t.Errorf("Fast Path FTS span should be skipped: %+v", saved.Spans[1])
	}
}

func TestAskTraceRecordsFailure(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mock := &mockLLM{turns: []func([]llm.Message, []llm.ToolDef, llm.DeltaFunc) (*llm.ChatResult, error){
		func(_ []llm.Message, _ []llm.ToolDef, _ llm.DeltaFunc) (*llm.ChatResult, error) {
			return nil, errors.New("模型不可用")
		},
	}}
	_, err = NewRunner(store, mock).Run(ctx, RunRequest{UserQuery: "失败也要记录"}, nil)
	if err == nil || !strings.Contains(err.Error(), "模型不可用") {
		t.Fatalf("unexpected run error: %v", err)
	}
	list, total, listErr := trace.NewStore(store.RawDB()).List(ctx, trace.ListParams{Kind: trace.KindAsk})
	if listErr != nil || total != 1 {
		t.Fatalf("expected one failure trace, total=%d err=%v", total, listErr)
	}
	if list[0].Status != trace.StatusError || !strings.Contains(list[0].ErrorMessage, "模型不可用") {
		t.Errorf("unexpected failure trace: %+v", list[0])
	}
	if len(list[0].Spans) != 5 {
		t.Errorf("failure trace should still carry five spans: %+v", list[0].Spans)
	}
}
