package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestSourceMigrationIdempotentOnLegacyDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	// Simulate an older PayaBase SQLite database created before source_type/source_uri/source_meta_json existed.
	raw, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	legacyDDL := `
		CREATE TABLE knowledge_bases (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE documents (
			id TEXT PRIMARY KEY,
			kb_id TEXT NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			file_type TEXT NOT NULL,
			file_size INTEGER NOT NULL,
			file_path TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			content_md TEXT NOT NULL,
			outline_json TEXT NOT NULL DEFAULT '[]',
			char_count INTEGER NOT NULL DEFAULT 0,
			section_count INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(kb_id, content_hash)
		);
		CREATE TABLE messages (
			id TEXT PRIMARY KEY,
			conversation_id TEXT NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL,
			tool_trace_json TEXT NOT NULL DEFAULT '[]',
			citations_json TEXT NOT NULL DEFAULT '[]',
			latency_ms INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO knowledge_bases (id, name) VALUES ('kb-legacy', 'Legacy KB');
		INSERT INTO documents (id, kb_id, title, file_type, file_size, file_path, content_hash, content_md, char_count, section_count)
		VALUES ('doc-legacy', 'kb-legacy', 'old.md', 'md', 10, '/tmp/old.md', 'hash-old', '# Old', 5, 1);
	`
	if _, err := raw.Exec(legacyDDL); err != nil {
		t.Fatalf("exec legacy ddl: %v", err)
	}
	_ = raw.Close()

	// Open with Store.Open (first migration).
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	doc, err := store.GetDocument(context.Background(), "kb-legacy", "doc-legacy", false)
	if err != nil {
		t.Fatalf("get legacy doc: %v", err)
	}
	if doc.SourceType != SourceTypeUpload {
		t.Fatalf("expected default source_type=%q, got %q", SourceTypeUpload, doc.SourceType)
	}
	if doc.SourceURI != "" {
		t.Fatalf("expected empty source_uri, got %q", doc.SourceURI)
	}
	if doc.SourceMetaJSON != "{}" {
		t.Fatalf("expected default source_meta_json='{}', got %q", doc.SourceMetaJSON)
	}
	_ = store.Close()

	// Re-open to verify migration is strictly idempotent.
	store2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-open migrated store: %v", err)
	}
	defer store2.Close()

	docs, err := store2.ListDocuments(context.Background(), "kb-legacy", "")
	if err != nil || len(docs) != 1 || docs[0].SourceType != SourceTypeUpload {
		t.Fatalf("unexpected docs after idempotent reopen: len=%d err=%v", len(docs), err)
	}
}

func TestSourceURILookupUpsertAndMetaUpdate(t *testing.T) {
	ctx := context.Background()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	if err := store.CreateKB(ctx, &KnowledgeBase{ID: "kb1", Name: "Test KB"}); err != nil {
		t.Fatalf("create kb: %v", err)
	}

	sourceURI := "feishu://wiki/wikcnTest001"
	docV1 := &Document{
		ID:             "doc-fs-1",
		KBID:           "kb1",
		Title:          "飞书架构设计",
		FileType:       "md",
		FileSize:       128,
		FilePath:       "/tmp/doc-fs-1.md",
		ContentHash:    "hash-v1",
		ContentMD:      "# 飞书架构设计\n\n废弃旧词：克苏鲁实验分支。",
		Outline:        []OutlineItem{{SectionNo: 1, Heading: "飞书架构设计", Level: 1, StartLine: 1, EndLine: 3, CharCount: 24}},
		CharCount:      24,
		ParseStatus:    ParseStatusReady,
		ParseEngine:    "feishu",
		SourceType:     SourceTypeFeishu,
		SourceURI:      sourceURI,
		SourceMetaJSON: `{"revision_id":1,"web_url":"https://feishu.cn/wiki/wikcnTest001"}`,
	}
	secsV1 := []DocSection{{
		SectionNo: 1, Heading: "飞书架构设计", Level: 1, StartLine: 1, EndLine: 3,
		Content: "# 飞书架构设计\n\n废弃旧词：克苏鲁实验分支。", CharCount: 24,
	}}

	updated, err := store.UpsertDocumentBySourceURI(ctx, docV1, secsV1)
	if err != nil {
		t.Fatalf("upsert v1: %v", err)
	}
	if updated {
		t.Fatalf("expected updated=false on first insert")
	}

	found, err := store.FindDocumentBySourceURI(ctx, "kb1", sourceURI)
	if err != nil || found == nil {
		t.Fatalf("FindDocumentBySourceURI failed: found=%v err=%v", found, err)
	}
	if found.ID != "doc-fs-1" || found.SourceType != SourceTypeFeishu {
		t.Fatalf("unexpected found doc: %+v", found)
	}

	// Re-importing the same source_uri overwrites in place while keeping the same document ID.
	docV2 := &Document{
		ID:             "doc-fs-new-id-should-be-replaced",
		KBID:           "kb1",
		Title:          "飞书架构设计 v2",
		FileType:       "md",
		FileSize:       256,
		FilePath:       "/tmp/doc-fs-1.md",
		ContentHash:    "hash-v2",
		ContentMD:      "# 飞书架构设计 v2\n\n第二版方案：支持按 revision_id 增量同步。",
		Outline:        []OutlineItem{{SectionNo: 1, Heading: "飞书架构设计 v2", Level: 1, StartLine: 1, EndLine: 3, CharCount: 34}},
		CharCount:      34,
		ParseStatus:    ParseStatusReady,
		ParseEngine:    "feishu",
		SourceType:     SourceTypeFeishu,
		SourceURI:      sourceURI,
		SourceMetaJSON: `{"revision_id":2,"web_url":"https://feishu.cn/wiki/wikcnTest001"}`,
	}
	secsV2 := []DocSection{{
		SectionNo: 1, Heading: "飞书架构设计 v2", Level: 1, StartLine: 1, EndLine: 3,
		Content: "# 飞书架构设计 v2\n\n第二版方案：支持按 revision_id 增量同步。", CharCount: 34,
	}}

	updated, err = store.UpsertDocumentBySourceURI(ctx, docV2, secsV2)
	if err != nil {
		t.Fatalf("upsert v2: %v", err)
	}
	if !updated {
		t.Fatalf("expected updated=true on overwrite")
	}
	if docV2.ID != "doc-fs-1" {
		t.Fatalf("expected overwritten doc to preserve ID doc-fs-1, got %q", docV2.ID)
	}

	// Verify FTS5 reflects v2 content and no longer matches v1-only text.
	hitsV2, err := store.SearchSections(ctx, "kb1", "", "增量同步", 5)
	if err != nil || len(hitsV2) == 0 {
		t.Fatalf("expected FTS5 hit for v2 content, got len=%d err=%v", len(hitsV2), err)
	}
	hitsV1Only, err := store.SearchSections(ctx, "kb1", "", "克苏鲁实验", 5)
	if err != nil || len(hitsV1Only) != 0 {
		t.Fatalf("expected v1-only FTS5 entry to be replaced, got len=%d err=%v", len(hitsV1Only), err)
	}

	// Update source_meta_json independently.
	newMeta := `{"revision_id":2,"synced_at":"2027-01-01T00:10:00Z","web_url":"https://feishu.cn/wiki/wikcnTest001"}`
	if err := store.UpdateDocumentSourceMeta(ctx, "kb1", "doc-fs-1", newMeta); err != nil {
		t.Fatalf("UpdateDocumentSourceMeta: %v", err)
	}
	reloaded, err := store.GetDocument(ctx, "kb1", "doc-fs-1", false)
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if reloaded.SourceMetaJSON != newMeta {
		t.Fatalf("expected source_meta_json=%q, got %q", newMeta, reloaded.SourceMetaJSON)
	}

	feishuDocs, err := store.ListDocumentsBySourceType(ctx, "kb1", SourceTypeFeishu)
	if err != nil || len(feishuDocs) != 1 {
		t.Fatalf("expected 1 feishu doc, got len=%d err=%v", len(feishuDocs), err)
	}
}
