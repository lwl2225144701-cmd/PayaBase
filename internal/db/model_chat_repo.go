package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ErrConflict indicates a unique constraint conflict (e.g. duplicate model label).
var ErrConflict = errors.New("conflict")

// ==================== LLM Models ====================

func (s *Store) CreateModel(ctx context.Context, m *LLMModel) error {
	now := time.Now().UTC()
	m.CreatedAt = now
	m.UpdatedAt = now
	if m.TimeoutSec <= 0 {
		m.TimeoutSec = 90
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// If this is the first model ever added, make it default automatically.
	var existingCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM llm_models`).Scan(&existingCount); err != nil {
		return err
	}
	if existingCount == 0 {
		m.IsDefault = true
	}

	if m.IsDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE llm_models SET is_default = 0`); err != nil {
			return err
		}
	}

	isDef := 0
	if m.IsDefault {
		isDef = 1
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO llm_models (
			id, label, provider, base_url, api_key_encrypted,
			model_name, is_default, timeout_sec, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		m.ID, m.Label, m.Provider, m.BaseURL, m.APIKeyEncrypted,
		m.ModelName, isDef, m.TimeoutSec, now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ErrConflict
		}
		return err
	}

	m.HasAPIKey = len(m.APIKeyEncrypted) > 0
	return tx.Commit()
}

func (s *Store) ListModels(ctx context.Context) ([]LLMModel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, label, provider, base_url, api_key_encrypted,
		       model_name, is_default, timeout_sec, created_at, updated_at
		FROM llm_models
		ORDER BY is_default DESC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	models := make([]LLMModel, 0)
	for rows.Next() {
		var m LLMModel
		var isDef int
		if err := rows.Scan(
			&m.ID, &m.Label, &m.Provider, &m.BaseURL, &m.APIKeyEncrypted,
			&m.ModelName, &isDef, &m.TimeoutSec, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		m.IsDefault = isDef == 1
		m.HasAPIKey = len(m.APIKeyEncrypted) > 0
		models = append(models, m)
	}
	return models, rows.Err()
}

func (s *Store) GetModel(ctx context.Context, id string) (*LLMModel, error) {
	var m LLMModel
	var isDef int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, label, provider, base_url, api_key_encrypted,
		       model_name, is_default, timeout_sec, created_at, updated_at
		FROM llm_models
		WHERE id = ?
	`, id).Scan(
		&m.ID, &m.Label, &m.Provider, &m.BaseURL, &m.APIKeyEncrypted,
		&m.ModelName, &isDef, &m.TimeoutSec, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.IsDefault = isDef == 1
	m.HasAPIKey = len(m.APIKeyEncrypted) > 0
	return &m, nil
}

func (s *Store) GetDefaultModel(ctx context.Context) (*LLMModel, error) {
	var m LLMModel
	var isDef int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, label, provider, base_url, api_key_encrypted,
		       model_name, is_default, timeout_sec, created_at, updated_at
		FROM llm_models
		ORDER BY is_default DESC, created_at ASC
		LIMIT 1
	`).Scan(
		&m.ID, &m.Label, &m.Provider, &m.BaseURL, &m.APIKeyEncrypted,
		&m.ModelName, &isDef, &m.TimeoutSec, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.IsDefault = isDef == 1
	m.HasAPIKey = len(m.APIKeyEncrypted) > 0
	return &m, nil
}

// UpdateModel updates fields on an existing model; if updateKey is false, existing
// api_key_encrypted is preserved untouched.
func (s *Store) UpdateModel(ctx context.Context, m *LLMModel, updateKey bool) (*LLMModel, error) {
	now := time.Now().UTC()
	if m.TimeoutSec <= 0 {
		m.TimeoutSec = 90
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if m.IsDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE llm_models SET is_default = 0`); err != nil {
			return nil, err
		}
	}

	isDef := 0
	if m.IsDefault {
		isDef = 1
	}

	var res sql.Result
	if updateKey {
		res, err = tx.ExecContext(ctx, `
			UPDATE llm_models
			SET label = ?, provider = ?, base_url = ?, api_key_encrypted = ?,
			    model_name = ?, is_default = ?, timeout_sec = ?, updated_at = ?
			WHERE id = ?
		`, m.Label, m.Provider, m.BaseURL, m.APIKeyEncrypted, m.ModelName, isDef, m.TimeoutSec, now, m.ID)
	} else {
		res, err = tx.ExecContext(ctx, `
			UPDATE llm_models
			SET label = ?, provider = ?, base_url = ?,
			    model_name = ?, is_default = ?, timeout_sec = ?, updated_at = ?
			WHERE id = ?
		`, m.Label, m.Provider, m.BaseURL, m.ModelName, isDef, m.TimeoutSec, now, m.ID)
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrConflict
		}
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetModel(ctx, m.ID)
}

func (s *Store) SetDefaultModel(ctx context.Context, id string) (*LLMModel, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM llm_models WHERE id = ?`, id).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE llm_models SET is_default = 0`); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE llm_models SET is_default = 1, updated_at = ? WHERE id = ?`, time.Now().UTC(), id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetModel(ctx, id)
}

func (s *Store) DeleteModel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM llm_models WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ==================== Conversations & Messages ====================

func (s *Store) CreateConversation(ctx context.Context, c *Conversation) error {
	now := time.Now().UTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	var kbArg any
	if c.KBID != "" {
		kbArg = c.KBID
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO conversations (id, kb_id, model_id, title, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, c.ID, kbArg, c.ModelID, c.Title, now, now)
	return err
}

func (s *Store) ListConversations(ctx context.Context, limit int) ([]Conversation, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.id,
			COALESCE(c.kb_id, ''),
			c.model_id,
			c.title,
			COUNT(m.id) AS message_count,
			c.created_at,
			c.updated_at
		FROM conversations c
		LEFT JOIN messages m ON m.conversation_id = c.id
		GROUP BY c.id
		ORDER BY c.updated_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	convs := make([]Conversation, 0)
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(
			&c.ID, &c.KBID, &c.ModelID, &c.Title,
			&c.MessageCount, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		convs = append(convs, c)
	}
	return convs, rows.Err()
}

func (s *Store) GetConversation(ctx context.Context, id string) (*Conversation, error) {
	var c Conversation
	err := s.db.QueryRowContext(ctx, `
		SELECT
			c.id,
			COALESCE(c.kb_id, ''),
			c.model_id,
			c.title,
			COUNT(m.id) AS message_count,
			c.created_at,
			c.updated_at
		FROM conversations c
		LEFT JOIN messages m ON m.conversation_id = c.id
		WHERE c.id = ?
		GROUP BY c.id
	`, id).Scan(
		&c.ID, &c.KBID, &c.ModelID, &c.Title,
		&c.MessageCount, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) UpdateConversation(ctx context.Context, id string, title, kbID, modelID *string) (*Conversation, error) {
	cur, err := s.GetConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	if title != nil {
		cur.Title = strings.TrimSpace(*title)
	}
	if kbID != nil {
		cur.KBID = strings.TrimSpace(*kbID)
	}
	if modelID != nil {
		cur.ModelID = strings.TrimSpace(*modelID)
	}

	var kbArg any
	if cur.KBID != "" {
		kbArg = cur.KBID
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET title = ?, kb_id = ?, model_id = ?, updated_at = ? WHERE id = ?
	`, cur.Title, kbArg, cur.ModelID, now, id); err != nil {
		return nil, err
	}
	return s.GetConversation(ctx, id)
}

func (s *Store) DeleteConversation(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AddMessage(ctx context.Context, m *Message) error {
	now := time.Now().UTC()
	m.CreatedAt = now
	if m.ToolTrace == nil {
		m.ToolTrace = []ToolTraceItem{}
	}
	if m.Citations == nil {
		m.Citations = []Citation{}
	}
	traceJSON, err := json.Marshal(m.ToolTrace)
	if err != nil {
		return err
	}
	citJSON, err := json.Marshal(m.Citations)
	if err != nil {
		return err
	}
	scopeJSON := "{}"
	if m.ScopeMeta != nil {
		if b, err := json.Marshal(m.ScopeMeta); err == nil {
			scopeJSON = string(b)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, content, tool_trace_json, citations_json, scope_meta_json, latency_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, m.ID, m.ConversationID, m.Role, m.Content, string(traceJSON), string(citJSON), scopeJSON, m.LatencyMS, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET updated_at = ? WHERE id = ?`, now, m.ConversationID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListMessages returns all messages in a conversation in chronological order.
func (s *Store) ListMessages(ctx context.Context, convID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, conversation_id, role, content, tool_trace_json, citations_json, scope_meta_json, latency_ms, created_at
		FROM messages
		WHERE conversation_id = ?
		ORDER BY created_at ASC, rowid ASC
	`, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMessages(rows)
}

// GetRecentMessages returns the latest limit messages in chronological order
// (newest N rows reversed, fixing V1's oldest-N bug).
func (s *Store) GetRecentMessages(ctx context.Context, convID string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 12
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, conversation_id, role, content, tool_trace_json, citations_json, scope_meta_json, latency_ms, created_at
		FROM messages
		WHERE conversation_id = ?
		ORDER BY created_at DESC, rowid DESC
		LIMIT ?
	`, convID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	msgs, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, nil
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	msgs := make([]Message, 0)
	for rows.Next() {
		var m Message
		var traceJSON, citJSON, scopeJSON string
		if err := rows.Scan(
			&m.ID, &m.ConversationID, &m.Role, &m.Content,
			&traceJSON, &citJSON, &scopeJSON, &m.LatencyMS, &m.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(traceJSON), &m.ToolTrace)
		_ = json.Unmarshal([]byte(citJSON), &m.Citations)
		if strings.TrimSpace(scopeJSON) != "" && strings.TrimSpace(scopeJSON) != "{}" {
			var sm ScopeMeta
			if err := json.Unmarshal([]byte(scopeJSON), &sm); err == nil && (sm.TotalDocs > 0 || sm.ScopedDocs > 0) {
				m.ScopeMeta = &sm
			}
		}
		if m.ToolTrace == nil {
			m.ToolTrace = []ToolTraceItem{}
		}
		if m.Citations == nil {
			m.Citations = []Citation{}
		}
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

// GetAllKBSectionsForFastPath loads all sections of a small KB in stable order for direct
// Fast Path prompt injection.
func (s *Store) GetAllKBSectionsForFastPath(ctx context.Context, kbID string) ([]FastPathSection, error) {
	return s.GetKBSectionsForFastPathScoped(ctx, kbID, nil)
}

// GetKBSectionsForFastPathScoped loads sections for a KB, optionally restricted to docIDs.
func (s *Store) GetKBSectionsForFastPathScoped(ctx context.Context, kbID string, docIDs []string) ([]FastPathSection, error) {
	var b strings.Builder
	b.WriteString(`
		SELECT s.doc_id, d.title, s.section_no, s.heading, s.start_line, s.end_line, s.content
		FROM doc_sections s
		JOIN documents d ON d.id = s.doc_id
		WHERE s.kb_id = ?
	`)
	args := []any{kbID}
	appendDocIDFilter(&b, &args, dedupeNonEmptyStrings(docIDs))
	b.WriteString(" ORDER BY d.created_at ASC, s.section_no ASC")

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FastPathSection, 0)
	for rows.Next() {
		var item FastPathSection
		if err := rows.Scan(
			&item.DocID, &item.DocTitle, &item.SectionNo,
			&item.Heading, &item.StartLine, &item.EndLine, &item.Content,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
