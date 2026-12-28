package db

import (
	"context"
	"strings"
	"testing"
)

func TestTokenizeForIndex(t *testing.T) {
	got := TokenizeForIndex("差旅报销流程支持 v2.1.0 和 HTTP_PROXY 接口")
	for _, want := range []string{"差旅", "旅报", "报销", "销流", "流程", "v2.1.0", "v2", "http_proxy", "http", "proxy"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected token %q in %q", want, got)
		}
	}
}

func TestSearchSectionsChineseAndEnglish(t *testing.T) {
	ctx := context.Background()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	kb := &KnowledgeBase{ID: "kb-1", Name: "制度库"}
	if err := store.CreateKB(ctx, kb); err != nil {
		t.Fatalf("create kb: %v", err)
	}

	doc1 := &Document{
		ID:          "doc-1",
		KBID:        kb.ID,
		Title:       "差旅与报销制度.md",
		FileType:    "md",
		FileSize:    512,
		FilePath:    "/tmp/doc-1.md",
		ContentHash: "hash-1",
		ContentMD:   "# 差旅制度\n\n## 住宿标准\n一线城市差旅住宿上限为 500 元/晚。\n\n## 交通补贴\n高铁二等座据实报销，需保留电子发票。",
		Outline: []OutlineItem{
			{SectionNo: 1, Heading: "差旅制度 > 住宿标准", Level: 2},
			{SectionNo: 2, Heading: "差旅制度 > 交通补贴", Level: 2},
		},
		CharCount: 80,
	}
	sec1 := []DocSection{
		{
			SectionNo: 1,
			Heading:   "差旅制度 > 住宿标准",
			Level:     2,
			StartLine: 3,
			EndLine:   4,
			Content:   "## 住宿标准\n一线城市差旅住宿上限为 500 元/晚。",
			CharCount: 25,
		},
		{
			SectionNo: 2,
			Heading:   "差旅制度 > 交通补贴",
			Level:     2,
			StartLine: 6,
			EndLine:   7,
			Content:   "## 交通补贴\n高铁二等座据实报销，需保留电子发票。",
			CharCount: 26,
		},
	}
	if err := store.CreateDocumentWithSections(ctx, doc1, sec1); err != nil {
		t.Fatalf("insert doc1: %v", err)
	}

	doc2 := &Document{
		ID:          "doc-2",
		KBID:        kb.ID,
		Title:       "网关接口规范.md",
		FileType:    "md",
		FileSize:    256,
		FilePath:    "/tmp/doc-2.md",
		ContentHash: "hash-2",
		ContentMD:   "# API 规范\n\n服务 v2.1.0 启用限流，HTTP_PROXY 仅用于内网调试。年假需提前 3 天申请。",
		Outline:     []OutlineItem{{SectionNo: 1, Heading: "API 规范", Level: 1}},
		CharCount:   50,
	}
	sec2 := []DocSection{
		{
			SectionNo: 1,
			Heading:   "API 规范",
			Level:     1,
			StartLine: 1,
			EndLine:   3,
			Content:   "# API 规范\n\n服务 v2.1.0 启用限流，HTTP_PROXY 仅用于内网调试。年假需提前 3 天申请。",
			CharCount: 50,
		},
	}
	if err := store.CreateDocumentWithSections(ctx, doc2, sec2); err != nil {
		t.Fatalf("insert doc2: %v", err)
	}

	cases := []struct {
		name      string
		query     string
		wantDocID string
		wantSecNo int
	}{
		{"1-char Chinese", "假", "doc-2", 1},
		{"2-char Chinese", "报销", "doc-1", 2},
		{"3-char Chinese", "电子发", "doc-1", 2},
		{"4-char Chinese", "住宿标准", "doc-1", 1},
		{"natural language question", "差旅住宿上限是多少？", "doc-1", 1},
		{"english + version", "v2.1.0 限流", "doc-2", 1},
		{"compound snake_case part", "proxy", "doc-2", 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, err := store.SearchSections(ctx, kb.ID, "", tc.query, 5)
			if err != nil {
				t.Fatalf("search %q failed: %v", tc.query, err)
			}
			if len(hits) == 0 {
				t.Fatalf("search %q returned 0 hits", tc.query)
			}
			if hits[0].DocID != tc.wantDocID || hits[0].SectionNo != tc.wantSecNo {
				t.Errorf("search %q top hit = (%s, sec %d), want (%s, sec %d)",
					tc.query, hits[0].DocID, hits[0].SectionNo, tc.wantDocID, tc.wantSecNo)
			}
		})
	}

	// Ensure hostile FTS5 operators never cause syntax errors.
	for _, tricky := range []string{`C++`, `foo:bar`, `OR NOT (test)`, `"unclosed`, `***`} {
		if _, err := store.SearchSections(ctx, kb.ID, "", tricky, 5); err != nil {
			t.Errorf("tricky query %q caused error: %v", tricky, err)
		}
	}

	// Verify doc-scoped search filters properly.
	scopedHits, err := store.SearchSections(ctx, kb.ID, "doc-2", "住宿", 5)
	if err != nil {
		t.Fatalf("scoped search error: %v", err)
	}
	if len(scopedHits) != 0 {
		t.Errorf("expected 0 hits in doc-2 for 住宿, got %d", len(scopedHits))
	}

	// Verify section window.
	win, err := store.GetSectionWindow(ctx, "doc-1", 1, 1)
	if err != nil || len(win) != 2 {
		t.Fatalf("expected 2 sections in window, got %d (err=%v)", len(win), err)
	}

	// Verify FTS5 trigger cleans index on document delete & KB delete.
	if _, err := store.DeleteDocument(ctx, kb.ID, "doc-1"); err != nil {
		t.Fatalf("delete doc1: %v", err)
	}
	afterDel, err := store.SearchSections(ctx, kb.ID, "", "住宿标准", 5)
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected 0 hits after doc delete, got %d (err=%v)", len(afterDel), err)
	}

	if _, err := store.DeleteKB(ctx, kb.ID); err != nil {
		t.Fatalf("delete kb: %v", err)
	}
	var remainingFTS int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM doc_sections_fts`).Scan(&remainingFTS); err != nil {
		t.Fatalf("count fts: %v", err)
	}
	if remainingFTS != 0 {
		t.Errorf("expected 0 FTS rows after KB delete, got %d", remainingFTS)
	}
}
