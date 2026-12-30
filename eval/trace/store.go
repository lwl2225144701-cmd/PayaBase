package trace

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed schema.sql
var schemaSQL string

const DefaultRetention = 1000

// EnsureSchema creates the traces table and indexes. It is safe to call on every startup.
func EnsureSchema(db *sql.DB) error {
	if _, err := db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("apply trace schema: %w", err)
	}
	// Older M1 development databases may already have a traces table without
	// evidence/citation detail columns. CREATE TABLE IF NOT EXISTS will not add
	// them, so detect and add missing columns idempotently.
	rows, err := db.Query(`PRAGMA table_info(traces)`)
	if err != nil {
		return fmt.Errorf("inspect trace columns: %w", err)
	}
	have := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		have[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, col := range []struct{ name, definition string }{
		{"citations_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"evidence_json", "TEXT NOT NULL DEFAULT '[]'"},
	} {
		if have[col.name] {
			continue
		}
		if _, err := db.Exec("ALTER TABLE traces ADD COLUMN " + col.name + " " + col.definition); err != nil {
			return fmt.Errorf("add traces.%s: %w", col.name, err)
		}
	}
	return nil
}

// Store persists call traces in PayaBase's existing SQLite database.
type Store struct {
	db        *sql.DB
	retention int
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db, retention: DefaultRetention}
}

// SetRetention overrides the default row cap (primarily for tests).
func (s *Store) SetRetention(n int) {
	if n > 0 {
		s.retention = n
	}
}

// Insert saves a completed trace and prunes records older than the retention window.
func (s *Store) Insert(ctx context.Context, t *Trace) error {
	if t == nil {
		return errors.New("nil trace")
	}
	if t.ID == "" {
		t.ID = NewID()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.Spans == nil {
		t.Spans = NewSpans()
	}
	if t.Citations == nil {
		t.Citations = []Citation{}
	}
	if t.Evidence == nil {
		t.Evidence = []Citation{}
	}
	spansJSON, err := json.Marshal(t.Spans)
	if err != nil {
		return fmt.Errorf("marshal trace spans: %w", err)
	}
	citationsJSON, err := json.Marshal(t.Citations)
	if err != nil {
		return fmt.Errorf("marshal trace citations: %w", err)
	}
	evidenceJSON, err := json.Marshal(t.Evidence)
	if err != nil {
		return fmt.Errorf("marshal trace evidence: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO traces (
			id, kind, kb_id, conversation_id, message_id, label, model_label,
			status, error_message, total_ms, ttft_ms, llm_calls,
			input_tokens, output_tokens, total_tokens, usage_reported,
			citation_count, hallucinated_citation_count, tool_rounds, fast_path,
			spans_json, citations_json, evidence_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		t.ID, t.Kind, t.KBID, t.ConversationID, t.MessageID, t.Label, t.ModelLabel,
		t.Status, t.ErrorMessage, t.TotalMS, t.TTFTMS, t.LLMCalls,
		t.InputTokens, t.OutputTokens, t.TotalTokens, boolInt(t.UsageReported),
		t.CitationCount, t.HallucinatedCitationCount, t.ToolRounds, boolInt(t.FastPath),
		string(spansJSON), string(citationsJSON), string(evidenceJSON), t.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert trace: %w", err)
	}
	if s.retention > 0 {
		_, _ = s.db.ExecContext(ctx, `
			DELETE FROM traces WHERE id NOT IN (
				SELECT id FROM traces ORDER BY created_at DESC, rowid DESC LIMIT ?
			)
		`, s.retention)
	}
	return nil
}

// UpdateMessageID links a successful Ask trace to its persisted assistant message.
func (s *Store) UpdateMessageID(ctx context.Context, traceID, messageID string) error {
	if strings.TrimSpace(traceID) == "" || strings.TrimSpace(messageID) == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE traces SET message_id = ? WHERE id = ?`, messageID, traceID)
	return err
}

// ListParams filters and paginates traces. Empty string fields mean "no filter".
type ListParams struct {
	Kind           string
	KBID           string
	ConversationID string
	Limit          int
	Offset         int
}

const MaxListLimit = 200

func normalizeListParams(p ListParams) ListParams {
	if p.Limit <= 0 {
		p.Limit = 50
	}
	if p.Limit > MaxListLimit {
		p.Limit = MaxListLimit
	}
	if p.Offset < 0 {
		p.Offset = 0
	}
	p.Kind = strings.TrimSpace(p.Kind)
	p.KBID = strings.TrimSpace(p.KBID)
	p.ConversationID = strings.TrimSpace(p.ConversationID)
	return p
}

// List returns traces newest-first plus the total number matching the filters.
func (s *Store) List(ctx context.Context, p ListParams) ([]Trace, int, error) {
	p = normalizeListParams(p)
	var conditions []string
	var args []any
	if p.Kind != "" {
		conditions = append(conditions, "kind = ?")
		args = append(args, p.Kind)
	}
	if p.KBID != "" {
		conditions = append(conditions, "kb_id = ?")
		args = append(args, p.KBID)
	}
	if p.ConversationID != "" {
		conditions = append(conditions, "conversation_id = ?")
		args = append(args, p.ConversationID)
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM traces"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count traces: %w", err)
	}

	queryArgs := append(append([]any{}, args...), p.Limit, p.Offset)
	rows, err := s.db.QueryContext(ctx, traceSelect+" FROM traces"+where+" ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list traces: %w", err)
	}
	defer rows.Close()
	list, err := scanTraces(rows)
	if err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// Get loads one trace by ID. sql.ErrNoRows is returned when it does not exist.
func (s *Store) Get(ctx context.Context, id string) (*Trace, error) {
	row := s.db.QueryRowContext(ctx, traceSelect+" FROM traces WHERE id = ?", id)
	t, err := scanTrace(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, fmt.Errorf("get trace: %w", err)
	}
	return t, nil
}

const traceSelect = `SELECT id, kind, kb_id, conversation_id, message_id, label, model_label,
	status, error_message, total_ms, ttft_ms, llm_calls,
	input_tokens, output_tokens, total_tokens, usage_reported,
	citation_count, hallucinated_citation_count, tool_rounds, fast_path,
	spans_json, citations_json, evidence_json, created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTrace(row rowScanner) (*Trace, error) {
	var t Trace
	var usage, fast int
	var spansJSON, citationsJSON, evidenceJSON string
	if err := row.Scan(
		&t.ID, &t.Kind, &t.KBID, &t.ConversationID, &t.MessageID, &t.Label, &t.ModelLabel,
		&t.Status, &t.ErrorMessage, &t.TotalMS, &t.TTFTMS, &t.LLMCalls,
		&t.InputTokens, &t.OutputTokens, &t.TotalTokens, &usage,
		&t.CitationCount, &t.HallucinatedCitationCount, &t.ToolRounds, &fast,
		&spansJSON, &citationsJSON, &evidenceJSON, &t.CreatedAt,
	); err != nil {
		return nil, err
	}
	t.UsageReported = usage != 0
	t.FastPath = fast != 0
	_ = json.Unmarshal([]byte(spansJSON), &t.Spans)
	if t.Spans == nil {
		t.Spans = NewSpans()
	}
	_ = json.Unmarshal([]byte(citationsJSON), &t.Citations)
	_ = json.Unmarshal([]byte(evidenceJSON), &t.Evidence)
	if t.Citations == nil {
		t.Citations = []Citation{}
	}
	if t.Evidence == nil {
		t.Evidence = []Citation{}
	}
	return &t, nil
}

func scanTraces(rows *sql.Rows) ([]Trace, error) {
	list := make([]Trace, 0)
	for rows.Next() {
		t, err := scanTrace(rows)
		if err != nil {
			return nil, fmt.Errorf("scan trace: %w", err)
		}
		list = append(list, *t)
	}
	return list, rows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
