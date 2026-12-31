package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"payabase/internal/db"
	"payabase/internal/llm"
)

type mockLLM struct {
	turns   []func(messages []llm.Message, tools []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error)
	callIdx int
}

func (m *mockLLM) ChatStream(_ context.Context, _ llm.ModelConfig, messages []llm.Message, tools []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error) {
	if m.callIdx >= len(m.turns) {
		return &llm.ChatResult{Content: "done"}, nil
	}
	fn := m.turns[m.callIdx]
	m.callIdx++
	return fn(messages, tools, onDelta)
}

func (m *mockLLM) TestConnection(_ context.Context, _ llm.ModelConfig) error { return nil }

func TestCitationRegistryDedupAndHallucinationFilter(t *testing.T) {
	reg := NewCitationRegistry()
	m1 := reg.Register("doc-1", "制度.md", 2, "住宿标准", 10, 20, "上限 500 元")
	m2 := reg.Register("doc-1", "制度.md", 2, "住宿标准", 10, 20, "上限 500 元")
	m3 := reg.Register("doc-1", "制度.md", 3, "交通标准", 21, 30, "高铁二等座")

	if m1 != "S1" || m2 != "S1" || m3 != "S2" {
		t.Fatalf("unexpected markers: m1=%s m2=%s m3=%s", m1, m2, m3)
	}

	// Answer cites S1 and hallucinated S99, omits S2
	used := reg.ExtractUsed("一线城市住宿上限 500 元[S1]，其他补贴见[S99]。")
	if len(used) != 1 || used[0].Marker != "S1" {
		t.Fatalf("expected only [S1], got %+v", used)
	}
}

func TestBuildOutlineSummaryTruncation(t *testing.T) {
	docs := make([]db.Document, 35)
	for i := range docs {
		docs[i] = db.Document{
			ID:        fmt.Sprintf("doc-%02d", i+1),
			Title:     fmt.Sprintf("文档%02d.md", i+1),
			CharCount: 100,
			Outline:   []db.OutlineItem{{SectionNo: 1, Heading: "第一章", Level: 1}},
		}
	}
	summary := BuildOutlineSummary(docs)
	if !strings.Contains(summary, "可通过 list_documents 查看") {
		t.Errorf("expected truncation note for >30 docs:\n%s", summary)
	}
}

func TestTopLevelHeadingsSkipsLegacyPDFPagePrefix(t *testing.T) {
	legacyOutline := []db.OutlineItem{
		{SectionNo: 1, Heading: "第 1 页 > 个人简介", Level: 3},
		{SectionNo: 2, Heading: "第 1 页 > 技术栈总结 > 后端", Level: 4},
		{SectionNo: 3, Heading: "第 2 页 > 项目经历", Level: 3},
		{SectionNo: 4, Heading: "第 3 页", Level: 2},
	}
	got := topLevelHeadings(legacyOutline, 5)
	want := []string{"个人简介", "技术栈总结", "项目经历"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("topLevelHeadings(legacy) = %v, want %v", got, want)
	}

	// Pure page-only outline (scanned PDF without semantic headings) falls back to page labels.
	scannedOutline := []db.OutlineItem{
		{SectionNo: 1, Heading: "第 1 页", Level: 2},
		{SectionNo: 2, Heading: "第 2 页", Level: 2},
	}
	gotScan := topLevelHeadings(scannedOutline, 5)
	wantScan := []string{"第 1 页", "第 2 页"}
	if strings.Join(gotScan, "|") != strings.Join(wantScan, "|") {
		t.Fatalf("topLevelHeadings(scanned) = %v, want %v", gotScan, wantScan)
	}
}

func TestRunnerFastPathSmallKB(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	kb := &db.KnowledgeBase{ID: "kb-small", Name: "小知识库"}
	_ = store.CreateKB(ctx, kb)
	_ = store.CreateDocumentWithSections(ctx, &db.Document{
		ID: "d1", KBID: kb.ID, Title: "差旅制度.md", FileType: "md", FileSize: 100,
		FilePath: "/tmp/d1.md", ContentHash: "h1", ContentMD: "# 住宿\n上限 500 元/晚。",
		Outline:   []db.OutlineItem{{SectionNo: 1, Heading: "住宿", Level: 1}},
		CharCount: 20,
	}, []db.DocSection{{
		SectionNo: 1, Heading: "住宿", Level: 1, StartLine: 1, EndLine: 2,
		Content: "# 住宿\n上限 500 元/晚。", CharCount: 20,
	}})

	mock := &mockLLM{
		turns: []func([]llm.Message, []llm.ToolDef, llm.DeltaFunc) (*llm.ChatResult, error){
			func(messages []llm.Message, tools []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error) {
				if len(tools) != 0 {
					t.Errorf("Fast Path must pass nil/empty tools, got %d", len(tools))
				}
				sys := messages[0].Content
				if !strings.Contains(sys, "## 全量文档内容") || !strings.Contains(sys, "[S1] 《差旅制度.md》 > 住宿") {
					t.Errorf("Fast Path system prompt missing full content or [S1] marker:\n%s", sys)
				}
				ans := "差旅住宿上限为 500 元/晚[S1]。"
				_ = onDelta(ans)
				return &llm.ChatResult{Content: ans}, nil
			},
		},
	}

	runner := NewRunner(store, mock)
	res, err := runner.Run(ctx, RunRequest{
		KBID:      kb.ID,
		UserQuery: "住宿上限多少？",
	}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !res.FastPath {
		t.Error("expected FastPath=true")
	}
	if len(res.Citations) != 1 || res.Citations[0].Marker != "S1" || res.Citations[0].DocID != "d1" {
		t.Errorf("unexpected citations: %+v", res.Citations)
	}
}

func TestRunnerToolPathMultiRoundAndDedup(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	kb := &db.KnowledgeBase{ID: "kb-large", Name: "大型规章库"}
	_ = store.CreateKB(ctx, kb)

	// Pad document above 8000 chars so Tool Path is chosen.
	padding := strings.Repeat("这是补充背景说明条款，用于模拟真实较长文档。", 420)
	_ = store.CreateDocumentWithSections(ctx, &db.Document{
		ID: "doc-policy", KBID: kb.ID, Title: "财务规章.md", FileType: "md", FileSize: 20000,
		FilePath: "/tmp/p.md", ContentHash: "hp", ContentMD: padding,
		Outline: []db.OutlineItem{
			{SectionNo: 1, Heading: "总则", Level: 1},
			{SectionNo: 2, Heading: "差旅 > 住宿标准", Level: 2},
			{SectionNo: 3, Heading: "差旅 > 餐补标准", Level: 2},
		},
		CharCount: 9500,
	}, []db.DocSection{
		{SectionNo: 1, Heading: "总则", Level: 1, StartLine: 1, EndLine: 5, Content: padding, CharCount: 9000},
		{SectionNo: 2, Heading: "差旅 > 住宿标准", Level: 2, StartLine: 6, EndLine: 10, Content: "| 城市 | 上限 |\n| --- | --- |\n| 一线 | 500元/晚 |", CharCount: 40},
		{SectionNo: 3, Heading: "差旅 > 餐补标准", Level: 2, StartLine: 11, EndLine: 14, Content: "每日餐补 100 元。", CharCount: 15},
	})

	mock := &mockLLM{
		turns: []func([]llm.Message, []llm.ToolDef, llm.DeltaFunc) (*llm.ChatResult, error){
			// Turn 1: LLM emits transition monologue + calls search_kb
			func(messages []llm.Message, tools []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error) {
				if len(tools) != 4 {
					t.Errorf("expected 4 tools, got %d", len(tools))
				}
				preamble := "我来检索一下差旅住宿标准相关文档。"
				_ = onDelta(preamble)
				return &llm.ChatResult{
					Content: preamble,
					ToolCalls: []llm.ToolCall{{
						ID:        "tc_1",
						Name:      "search_kb",
						Arguments: `{"query":"住宿标准"}`,
					}},
				}, nil
			},
			// Turn 2: LLM calls read_section(window=1) to read full table + adjacent section
			func(messages []llm.Message, _ []llm.ToolDef, _ llm.DeltaFunc) (*llm.ChatResult, error) {
				toolMsg := messages[len(messages)-1].Content
				if !strings.Contains(toolMsg, "[S1] 《财务规章.md》 > 差旅 > 住宿标准") {
					t.Errorf("search_kb output missing [S1] prefix:\n%s", toolMsg)
				}
				return &llm.ChatResult{
					ToolCalls: []llm.ToolCall{{
						ID:        "tc_2",
						Name:      "read_section",
						Arguments: `{"doc_id":"doc-policy","section_no":2,"window":1}`,
					}},
				}, nil
			},
			// Turn 3: LLM sees deduplicated [S1] for section 2 plus [S2]/[S3] for neighbors, streams grounded answer
			func(messages []llm.Message, _ []llm.ToolDef, onDelta llm.DeltaFunc) (*llm.ChatResult, error) {
				toolMsg := messages[len(messages)-1].Content
				if !strings.Contains(toolMsg, "[S1] 《财务规章.md》 > 差旅 > 住宿标准") {
					t.Errorf("section 2 should reuse [S1] without renumbering:\n%s", toolMsg)
				}
				if !strings.Contains(toolMsg, "餐补标准") {
					t.Errorf("window=1 should include section 3:\n%s", toolMsg)
				}
				ans := "一线城市住宿上限为 500 元/晚[S1]，餐补 100 元/天[S3]（忽略幻觉[S88]）。"
				_ = onDelta(ans)
				return &llm.ChatResult{Content: ans}, nil
			},
		},
	}

	var eventTypes []string
	runner := NewRunner(store, mock)
	res, err := runner.Run(ctx, RunRequest{
		KBID:      kb.ID,
		UserQuery: "一线城市住宿和餐补标准是什么？",
	}, func(ev Event) error {
		eventTypes = append(eventTypes, ev.Type)
		return nil
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.FastPath {
		t.Error("expected FastPath=false for large KB")
	}
	if len(res.ToolTrace) != 3 || res.ToolTrace[0].Tool != "note" || res.ToolTrace[1].Tool != "search_kb" || res.ToolTrace[2].Tool != "read_section" {
		t.Errorf("unexpected tool trace: %+v", res.ToolTrace)
	}
	if strings.Contains(res.Answer, "我来检索") {
		t.Errorf("transition monologue must be folded out of final answer, got: %s", res.Answer)
	}
	if len(res.Citations) != 2 || res.Citations[0].Marker != "S1" || res.Citations[1].Marker != "S3" {
		t.Errorf("expected verified [S1] & [S3] (with [S88] dropped), got %+v", res.Citations)
	}
	hasReset := false
	for _, et := range eventTypes {
		if et == "answer_reset" {
			hasReset = true
			break
		}
	}
	if !hasReset || len(eventTypes) < 4 || eventTypes[0] != "scope" || eventTypes[len(eventTypes)-1] != "citations" {
		t.Errorf("unexpected event sequence: %v", eventTypes)
	}
	if res.ScopeMeta == nil || res.ScopeMeta.ScopedDocs != 1 || res.ScopeMeta.TotalDocs != 1 {
		t.Errorf("unexpected scope meta: %+v", res.ScopeMeta)
	}
	if res.Trace == nil {
		t.Fatal("expected a persisted trace")
	}
	if res.Trace.LLMCalls != 3 || res.Trace.ToolRounds != 2 {
		t.Errorf("unexpected trace call counts: llm=%d tools=%d", res.Trace.LLMCalls, res.Trace.ToolRounds)
	}
	if res.Trace.CitationCount != 2 || res.Trace.HallucinatedCitationCount != 1 {
		t.Errorf("unexpected trace citation counts: %+v", res.Trace)
	}
	var ftsStatus, readStatus string
	for _, s := range res.Trace.Spans {
		switch s.Key {
		case "fts":
			ftsStatus = s.Status
		case "read":
			readStatus = s.Status
		}
	}
	if ftsStatus != "ok" || readStatus != "ok" {
		t.Errorf("tool path should mark fts/read as observed, got fts=%q read=%q", ftsStatus, readStatus)
	}
}
