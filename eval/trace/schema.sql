-- M1 call tracing. Owned by eval/trace; applied idempotently by EnsureSchema.
CREATE TABLE IF NOT EXISTS traces (
    id                          TEXT PRIMARY KEY,
    kind                        TEXT NOT NULL,
    kb_id                       TEXT NOT NULL DEFAULT '',
    conversation_id             TEXT NOT NULL DEFAULT '',
    message_id                  TEXT NOT NULL DEFAULT '',
    label                       TEXT NOT NULL DEFAULT '',
    model_label                 TEXT NOT NULL DEFAULT '',
    status                      TEXT NOT NULL DEFAULT 'ok',
    error_message               TEXT NOT NULL DEFAULT '',
    total_ms                    INTEGER NOT NULL DEFAULT 0,
    ttft_ms                     INTEGER NOT NULL DEFAULT 0,
    llm_calls                   INTEGER NOT NULL DEFAULT 0,
    input_tokens                INTEGER NOT NULL DEFAULT 0,
    output_tokens               INTEGER NOT NULL DEFAULT 0,
    total_tokens                INTEGER NOT NULL DEFAULT 0,
    usage_reported              INTEGER NOT NULL DEFAULT 0,
    citation_count              INTEGER NOT NULL DEFAULT 0,
    hallucinated_citation_count INTEGER NOT NULL DEFAULT 0,
    tool_rounds                 INTEGER NOT NULL DEFAULT 0,
    fast_path                   INTEGER NOT NULL DEFAULT 0,
    spans_json                  TEXT NOT NULL DEFAULT '[]',
    citations_json              TEXT NOT NULL DEFAULT '[]',
    evidence_json               TEXT NOT NULL DEFAULT '[]',
    created_at                  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_traces_created ON traces(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_traces_kind_created ON traces(kind, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_traces_kb_created ON traces(kb_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_traces_conv_created ON traces(conversation_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_traces_message ON traces(message_id);
