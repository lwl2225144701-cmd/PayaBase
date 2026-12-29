package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

// ComputeSourceSignature computes a deterministic SHA-256 fingerprint over participating
// documents (sorted by doc_id, hashing doc_id + content_hash). Used to detect stale
// deliverable snapshots whenever sources are added, removed, modified, or re-scoped.
func ComputeSourceSignature(docs []Document) string {
	if len(docs) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(docs))
	seen := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		if d.ID == "" {
			continue
		}
		if _, dup := seen[d.ID]; dup {
			continue
		}
		seen[d.ID] = struct{}{}
		pairs = append(pairs, d.ID+":"+d.ContentHash)
	}
	if len(pairs) == 0 {
		return ""
	}
	sort.Strings(pairs)
	sum := sha256.Sum256([]byte(strings.Join(pairs, "\n")))
	return hex.EncodeToString(sum[:])
}

// FilterDocsByIDs returns documents in allDocs matching docIDs (preserving order).
// If docIDs is empty, allDocs is returned untouched.
func FilterDocsByIDs(allDocs []Document, docIDs []string) []Document {
	clean := dedupeNonEmptyStrings(docIDs)
	if len(clean) == 0 {
		return allDocs
	}
	allow := make(map[string]struct{}, len(clean))
	for _, id := range clean {
		allow[id] = struct{}{}
	}
	out := make([]Document, 0, len(clean))
	for _, d := range allDocs {
		if _, ok := allow[d.ID]; ok {
			out = append(out, d)
		}
	}
	return out
}

// UpsertDeliverable stores or replaces the cached snapshot for (kb_id, kind).
func (s *Store) UpsertDeliverable(ctx context.Context, d *Deliverable) error {
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	if d.Citations == nil {
		d.Citations = []Citation{}
	}
	if d.ScopedDocIDs == nil {
		d.ScopedDocIDs = []string{}
	}
	if d.Format == "" {
		d.Format = "json"
	}

	citJSON, err := json.Marshal(d.Citations)
	if err != nil {
		return err
	}
	scopeIDsJSON, err := json.Marshal(d.ScopedDocIDs)
	if err != nil {
		return err
	}
	contentStr := ""
	if len(d.Content) > 0 {
		contentStr = string(d.Content)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO deliverables (
			id, kb_id, kind, title, format, content_json, markdown_text,
			citations_json, scoped_doc_ids_json, scoped_doc_count, total_doc_count,
			source_signature, fts_ms, latency_ms, model_label, instruction,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(kb_id, kind) DO UPDATE SET
			title               = excluded.title,
			format              = excluded.format,
			content_json        = excluded.content_json,
			markdown_text       = excluded.markdown_text,
			citations_json      = excluded.citations_json,
			scoped_doc_ids_json = excluded.scoped_doc_ids_json,
			scoped_doc_count    = excluded.scoped_doc_count,
			total_doc_count     = excluded.total_doc_count,
			source_signature    = excluded.source_signature,
			fts_ms              = excluded.fts_ms,
			latency_ms          = excluded.latency_ms,
			model_label         = excluded.model_label,
			instruction         = excluded.instruction,
			updated_at          = excluded.updated_at
	`,
		d.ID, d.KBID, string(d.Kind), d.Title, d.Format, contentStr, d.MarkdownText,
		string(citJSON), string(scopeIDsJSON), d.ScopedDocCount, d.TotalDocCount,
		d.SourceSignature, d.FTSMS, d.LatencyMS, d.ModelLabel, d.Instruction,
		d.CreatedAt, d.UpdatedAt,
	)
	return err
}

// GetDeliverable fetches the cached deliverable for (kbID, kind).
func (s *Store) GetDeliverable(ctx context.Context, kbID string, kind DeliverableKind) (*Deliverable, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, kb_id, kind, title, format, content_json, markdown_text,
		       citations_json, scoped_doc_ids_json, scoped_doc_count, total_doc_count,
		       source_signature, fts_ms, latency_ms, model_label, instruction,
		       created_at, updated_at
		FROM deliverables
		WHERE kb_id = ? AND kind = ?
	`, kbID, string(kind))
	d, err := scanDeliverableRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// ListDeliverables returns all cached deliverable snapshots for kbID.
func (s *Store) ListDeliverables(ctx context.Context, kbID string) ([]Deliverable, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kb_id, kind, title, format, content_json, markdown_text,
		       citations_json, scoped_doc_ids_json, scoped_doc_count, total_doc_count,
		       source_signature, fts_ms, latency_ms, model_label, instruction,
		       created_at, updated_at
		FROM deliverables
		WHERE kb_id = ?
		ORDER BY updated_at DESC
	`, kbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Deliverable, 0, 4)
	for rows.Next() {
		d, err := scanDeliverableRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// DeleteDeliverable removes one cached snapshot for (kbID, kind).
func (s *Store) DeleteDeliverable(ctx context.Context, kbID string, kind DeliverableKind) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM deliverables WHERE kb_id = ? AND kind = ?`, kbID, string(kind))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type deliverableScanner interface {
	Scan(dest ...any) error
}

func scanDeliverableRow(sc deliverableScanner) (*Deliverable, error) {
	var d Deliverable
	var kindStr, contentStr, citJSON, scopeIDsJSON string
	if err := sc.Scan(
		&d.ID, &d.KBID, &kindStr, &d.Title, &d.Format, &contentStr, &d.MarkdownText,
		&citJSON, &scopeIDsJSON, &d.ScopedDocCount, &d.TotalDocCount,
		&d.SourceSignature, &d.FTSMS, &d.LatencyMS, &d.ModelLabel, &d.Instruction,
		&d.CreatedAt, &d.UpdatedAt,
	); err != nil {
		return nil, err
	}
	d.Kind = DeliverableKind(kindStr)
	if strings.TrimSpace(contentStr) != "" {
		d.Content = json.RawMessage(contentStr)
	}
	_ = json.Unmarshal([]byte(citJSON), &d.Citations)
	_ = json.Unmarshal([]byte(scopeIDsJSON), &d.ScopedDocIDs)
	if d.Citations == nil {
		d.Citations = []Citation{}
	}
	if d.ScopedDocIDs == nil {
		d.ScopedDocIDs = []string{}
	}
	return &d, nil
}
