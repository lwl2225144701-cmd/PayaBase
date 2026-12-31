-- PayaBase V2 SQLite Schema (WAL + FTS5)

CREATE TABLE IF NOT EXISTS knowledge_bases (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS documents (
    id           TEXT PRIMARY KEY,
    kb_id        TEXT NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    title        TEXT NOT NULL,
    file_type    TEXT NOT NULL,
    file_size    INTEGER NOT NULL,
    file_path    TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    content_md   TEXT NOT NULL,
    outline_json TEXT NOT NULL DEFAULT '[]',
    char_count   INTEGER NOT NULL DEFAULT 0,
    section_count INTEGER NOT NULL DEFAULT 0,
    parse_status   TEXT NOT NULL DEFAULT 'ready',
    parse_progress TEXT NOT NULL DEFAULT '',
    parse_error    TEXT NOT NULL DEFAULT '',
    parse_engine   TEXT NOT NULL DEFAULT '',
    source_type      TEXT NOT NULL DEFAULT 'upload',
    source_uri       TEXT NOT NULL DEFAULT '',
    source_meta_json TEXT NOT NULL DEFAULT '{}',
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(kb_id, content_hash)
);

CREATE INDEX IF NOT EXISTS idx_documents_kb_created ON documents(kb_id, created_at DESC);

CREATE TABLE IF NOT EXISTS doc_sections (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    doc_id      TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    kb_id       TEXT NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    section_no  INTEGER NOT NULL,
    heading     TEXT NOT NULL DEFAULT '',
    level       INTEGER NOT NULL DEFAULT 0,
    start_line  INTEGER NOT NULL DEFAULT 1,
    end_line    INTEGER NOT NULL DEFAULT 1,
    content     TEXT NOT NULL,
    char_count  INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_doc_sections_doc ON doc_sections(doc_id, section_no);
CREATE INDEX IF NOT EXISTS idx_doc_sections_kb  ON doc_sections(kb_id);

-- FTS5 virtual table: rowid mirrors doc_sections.id for O(log N) joins & deletes.
-- Tokens are pre-segmented in Go (CJK bigrams + ASCII/technical terms).
CREATE VIRTUAL TABLE IF NOT EXISTS doc_sections_fts USING fts5(
    section_id UNINDEXED,
    doc_id     UNINDEXED,
    kb_id      UNINDEXED,
    title_tok,
    heading_tok,
    body_tok,
    tokenize = 'unicode61 remove_diacritics 2'
);

-- Keep FTS5 automatically synchronized on document or KB cascade deletes.
CREATE TRIGGER IF NOT EXISTS trg_doc_sections_ad
AFTER DELETE ON doc_sections BEGIN
    DELETE FROM doc_sections_fts WHERE rowid = OLD.id;
END;

CREATE TABLE IF NOT EXISTS llm_models (
    id                TEXT PRIMARY KEY,
    label             TEXT NOT NULL UNIQUE,
    provider          TEXT NOT NULL,
    base_url          TEXT NOT NULL,
    api_key_encrypted BLOB,
    model_name        TEXT NOT NULL,
    is_default        INTEGER NOT NULL DEFAULT 0,
    timeout_sec       INTEGER NOT NULL DEFAULT 90,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS conversations (
    id         TEXT PRIMARY KEY,
    kb_id      TEXT REFERENCES knowledge_bases(id) ON DELETE SET NULL,
    model_id   TEXT NOT NULL DEFAULT '',
    title      TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_conversations_updated ON conversations(updated_at DESC);

CREATE TABLE IF NOT EXISTS messages (
    id              TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role            TEXT NOT NULL,
    content         TEXT NOT NULL,
    tool_trace_json TEXT NOT NULL DEFAULT '[]',
    citations_json  TEXT NOT NULL DEFAULT '[]',
    scope_meta_json TEXT NOT NULL DEFAULT '{}',
    latency_ms      INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_messages_conv ON messages(conversation_id, created_at ASC);

CREATE TABLE IF NOT EXISTS deliverables (
    id                  TEXT PRIMARY KEY,
    kb_id               TEXT NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    kind                TEXT NOT NULL,
    title               TEXT NOT NULL DEFAULT '',
    format              TEXT NOT NULL DEFAULT 'json',
    content_json        TEXT NOT NULL DEFAULT '',
    markdown_text       TEXT NOT NULL DEFAULT '',
    citations_json      TEXT NOT NULL DEFAULT '[]',
    scoped_doc_ids_json TEXT NOT NULL DEFAULT '[]',
    scoped_doc_count    INTEGER NOT NULL DEFAULT 0,
    total_doc_count     INTEGER NOT NULL DEFAULT 0,
    source_signature    TEXT NOT NULL DEFAULT '',
    fts_ms              INTEGER NOT NULL DEFAULT 0,
    latency_ms          INTEGER NOT NULL DEFAULT 0,
    model_label         TEXT NOT NULL DEFAULT '',
    instruction         TEXT NOT NULL DEFAULT '',
    created_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(kb_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_deliverables_kb ON deliverables(kb_id, kind);

CREATE TABLE IF NOT EXISTS app_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
