package trace

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil { // idempotent
		t.Fatal(err)
	}
	return NewStore(db)
}

func sampleTrace(id, kind, kbID, convID string, created time.Time) *Trace {
	spans := NewSpans()
	SetSpan(spans, SpanScope, 2, SpanStatusOK, "")
	SetSpan(spans, SpanFTS, 7, SpanStatusOK, "")
	SetSpan(spans, SpanRead, 3, SpanStatusOK, "")
	SetSpan(spans, SpanLLM, 40, SpanStatusOK, "1 次模型调用，首字 10ms")
	SetSpan(spans, SpanCiteCheck, 1, SpanStatusOK, "")
	return &Trace{
		ID: id, Kind: kind, KBID: kbID, ConversationID: convID, MessageID: "msg-" + id,
		Label: "问题 " + id, ModelLabel: "测试模型", Status: StatusOK,
		TotalMS: 60, TTFTMS: 10, LLMCalls: 1,
		InputTokens: 100, OutputTokens: 20, TotalTokens: 120, UsageReported: true,
		CitationCount: 2, HallucinatedCitationCount: 1, ToolRounds: 1,
		FastPath: kind == KindAsk, Spans: spans, CreatedAt: created,
	}
}

func TestStoreLifecycleFiltersPaginationAndRetention(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	now := time.Now().UTC()
	if err := store.Insert(ctx, sampleTrace("t1", KindAsk, "kb1", "conv1", now.Add(-2*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := store.Insert(ctx, sampleTrace("t2", KindDeliverable, "kb1", "", now.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := store.Insert(ctx, sampleTrace("t3", KindAsk, "kb2", "conv2", now)); err != nil {
		t.Fatal(err)
	}

	got, err := store.Get(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if got.UsageReported != true || got.TotalTokens != 120 || len(got.Spans) != 5 || got.Spans[1].Key != SpanFTS {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	if err := store.UpdateMessageID(ctx, "t1", "new-message"); err != nil {
		t.Fatal(err)
	}
	got, _ = store.Get(ctx, "t1")
	if got.MessageID != "new-message" {
		t.Errorf("message id not updated: %q", got.MessageID)
	}

	list, total, err := store.List(ctx, ListParams{Kind: KindAsk})
	if err != nil || total != 2 || len(list) != 2 || list[0].ID != "t3" {
		t.Fatalf("kind filter = %v total=%d err=%v", ids(list), total, err)
	}
	list, total, _ = store.List(ctx, ListParams{KBID: "kb1"})
	if total != 2 || len(list) != 2 {
		t.Fatalf("kb filter = %v total=%d", ids(list), total)
	}
	list, total, _ = store.List(ctx, ListParams{ConversationID: "conv1"})
	if total != 1 || len(list) != 1 || list[0].ID != "t1" {
		t.Fatalf("conversation filter = %v total=%d", ids(list), total)
	}
	page, total, _ := store.List(ctx, ListParams{Limit: 1, Offset: 1})
	if total != 3 || len(page) != 1 || page[0].ID != "t2" {
		t.Fatalf("pagination = %v total=%d", ids(page), total)
	}
	if _, err := store.Get(ctx, "missing"); err != sql.ErrNoRows {
		t.Fatalf("missing trace error = %v", err)
	}

	store.SetRetention(2)
	if err := store.Insert(ctx, sampleTrace("t4", KindAsk, "kb1", "conv1", now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	after, total, _ := store.List(ctx, ListParams{})
	if total != 2 || len(after) != 2 || after[0].ID != "t4" || after[1].ID != "t3" {
		t.Fatalf("retention = %v total=%d", ids(after), total)
	}
}

func TestHTTPHandlers(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	for i := 0; i < 3; i++ {
		if err := store.Insert(ctx, sampleTrace(fmt.Sprintf("h%d", i+1), KindAsk, "kb1", "conv1", time.Now().Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	RegisterRoutes(mux, store)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/traces?kind=ask&limit=1&offset=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			Traces []Trace `json:"traces"`
			Total  int     `json:"total"`
			Limit  int     `json:"limit"`
			Offset int     `json:"offset"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Total != 3 || len(env.Data.Traces) != 1 || env.Data.Traces[0].ID != "h2" || env.Data.Limit != 1 || env.Data.Offset != 1 {
		t.Fatalf("unexpected list payload: %+v", env.Data)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/traces/h1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status=%d", rec.Code)
	}
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/api/traces/missing", http.StatusNotFound},
		{"/api/traces?kind=bad", http.StatusBadRequest},
		{"/api/traces?limit=201", http.StatusBadRequest},
		{"/api/traces?limit=x", http.StatusBadRequest},
		{"/api/traces?offset=-1", http.StatusBadRequest},
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.code {
			t.Errorf("%s status=%d want=%d body=%s", tc.path, rec.Code, tc.code, rec.Body.String())
		}
	}
}

func TestEnsureSchemaAddsDetailColumnsToExistingTraceTable(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	// Simulate the earlier M1 traces table before evidence/citation detail existed.
	for _, col := range []string{"citations_json", "evidence_json"} {
		if _, err := store.db.Exec("ALTER TABLE traces DROP COLUMN " + col); err != nil {
			t.Fatalf("drop %s: %v", col, err)
		}
	}
	if err := EnsureSchema(store.db); err != nil {
		t.Fatalf("EnsureSchema migration failed: %v", err)
	}
	tr := sampleTrace("migrated", KindAsk, "kb1", "conv1", time.Now())
	tr.Citations = []Citation{{Marker: "S1", DocID: "d1", DocTitle: "制度.md", SectionNo: 1, Heading: "年假", StartLine: 1, EndLine: 2, Snippet: "五天"}}
	tr.Evidence = []Citation{tr.Citations[0], Citation{Marker: "S2", DocID: "d2", DocTitle: "规程.md", SectionNo: 2, Heading: "休假", StartLine: 3, EndLine: 4, Snippet: "十天"}}
	if err := store.Insert(ctx, tr); err != nil {
		t.Fatalf("insert after migration: %v", err)
	}
	got, err := store.Get(ctx, "migrated")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Citations) != 1 || got.Citations[0].Marker != "S1" || len(got.Evidence) != 2 || got.Evidence[1].DocTitle != "规程.md" {
		t.Fatalf("detail columns not persisted: %+v", got)
	}
}

func ids(list []Trace) []string {
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i].ID
	}
	return out
}
