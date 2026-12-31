package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound indicates the requested record does not exist.
var ErrNotFound = errors.New("not found")

// ==================== Knowledge Bases ====================

func (s *Store) CreateKB(ctx context.Context, kb *KnowledgeBase) error {
	now := time.Now().UTC()
	kb.CreatedAt = now
	kb.UpdatedAt = now
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO knowledge_bases (id, name, description, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		kb.ID, kb.Name, kb.Description, now, now,
	)
	return err
}

func (s *Store) ListKBs(ctx context.Context) ([]KnowledgeBase, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			k.id,
			k.name,
			k.description,
			COUNT(d.id) AS doc_count,
			COALESCE(SUM(d.char_count), 0) AS total_chars,
			k.created_at,
			k.updated_at
		FROM knowledge_bases k
		LEFT JOIN documents d ON d.kb_id = k.id
		GROUP BY k.id
		ORDER BY k.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	kbs := make([]KnowledgeBase, 0)
	for rows.Next() {
		var kb KnowledgeBase
		if err := rows.Scan(
			&kb.ID, &kb.Name, &kb.Description,
			&kb.DocCount, &kb.TotalChars,
			&kb.CreatedAt, &kb.UpdatedAt,
		); err != nil {
			return nil, err
		}
		kbs = append(kbs, kb)
	}
	return kbs, rows.Err()
}

func (s *Store) GetKB(ctx context.Context, id string) (*KnowledgeBase, error) {
	var kb KnowledgeBase
	err := s.db.QueryRowContext(ctx, `
		SELECT
			k.id,
			k.name,
			k.description,
			COUNT(d.id) AS doc_count,
			COALESCE(SUM(d.char_count), 0) AS total_chars,
			k.created_at,
			k.updated_at
		FROM knowledge_bases k
		LEFT JOIN documents d ON d.kb_id = k.id
		WHERE k.id = ?
		GROUP BY k.id
	`, id).Scan(
		&kb.ID, &kb.Name, &kb.Description,
		&kb.DocCount, &kb.TotalChars,
		&kb.CreatedAt, &kb.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &kb, nil
}

func (s *Store) UpdateKB(ctx context.Context, id, name, description string) (*KnowledgeBase, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE knowledge_bases SET name = ?, description = ?, updated_at = ? WHERE id = ?`,
		name, description, now, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetKB(ctx, id)
}

// DeleteKB deletes a KB and returns all stored file paths belonging to its documents
// so the caller can clean up local disk files after commit.
func (s *Store) DeleteKB(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT file_path FROM documents WHERE kb_id = ?`, id)
	if err != nil {
		return nil, err
	}
	var filePaths []string
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err == nil && fp != "" {
			filePaths = append(filePaths, fp)
		}
	}
	rows.Close()

	res, err := s.db.ExecContext(ctx, `DELETE FROM knowledge_bases WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return filePaths, nil
}

// ==================== Documents & Sections ====================

func normalizeDocumentSourceDefaults(doc *Document) {
	if strings.TrimSpace(doc.SourceType) == "" {
		doc.SourceType = SourceTypeUpload
	}
	if strings.TrimSpace(doc.SourceMetaJSON) == "" {
		doc.SourceMetaJSON = "{}"
	}
}

// FindDocumentByHash checks whether a document with identical content already exists in kbID.
func (s *Store) FindDocumentByHash(ctx context.Context, kbID, contentHash string) (*Document, error) {
	var d Document
	var outlineJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE kb_id = ? AND content_hash = ?
	`, kbID, contentHash).Scan(
		&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
		&d.ContentHash, &outlineJSON, &d.CharCount, &d.SectionCount,
		&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
		&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
	if d.Outline == nil {
		d.Outline = []OutlineItem{}
	}
	normalizeDocumentSourceDefaults(&d)
	return &d, nil
}

// FindDocumentBySourceURI looks up a connector-imported document by (kb_id, source_uri).
func (s *Store) FindDocumentBySourceURI(ctx context.Context, kbID, sourceURI string) (*Document, error) {
	sourceURI = strings.TrimSpace(sourceURI)
	if sourceURI == "" {
		return nil, nil
	}
	var d Document
	var outlineJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE kb_id = ? AND source_uri = ?
	`, kbID, sourceURI).Scan(
		&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
		&d.ContentHash, &outlineJSON, &d.CharCount, &d.SectionCount,
		&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
		&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
	if d.Outline == nil {
		d.Outline = []OutlineItem{}
	}
	normalizeDocumentSourceDefaults(&d)
	return &d, nil
}

// ListDocumentsBySourceType returns all documents of a given source_type (e.g. "feishu") in a KB.
func (s *Store) ListDocumentsBySourceType(ctx context.Context, kbID, sourceType string) ([]Document, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE kb_id = ? AND source_type = ?
		ORDER BY created_at DESC
	`, kbID, sourceType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	docs := make([]Document, 0)
	for rows.Next() {
		var d Document
		var outlineJSON string
		if err := rows.Scan(
			&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
			&d.ContentHash, &outlineJSON, &d.CharCount, &d.SectionCount,
			&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
			&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
		if d.Outline == nil {
			d.Outline = []OutlineItem{}
		}
		normalizeDocumentSourceDefaults(&d)
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// UpdateDocumentSourceMeta updates only source_meta_json for a document (e.g. synced_at timestamp).
func (s *Store) UpdateDocumentSourceMeta(ctx context.Context, kbID, docID, sourceMetaJSON string) error {
	if strings.TrimSpace(sourceMetaJSON) == "" {
		sourceMetaJSON = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE documents
		SET source_meta_json = ?
		WHERE id = ? AND kb_id = ?
	`, sourceMetaJSON, docID, kbID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreatePendingDocument inserts a placeholder document record in 'pending' status
// for asynchronous background parsing (e.g. PDFs).
func (s *Store) CreatePendingDocument(ctx context.Context, doc *Document) error {
	now := time.Now().UTC()
	doc.CreatedAt = now
	doc.ContentMD = ""
	doc.Outline = []OutlineItem{}
	doc.CharCount = 0
	doc.SectionCount = 0
	doc.ParseStatus = ParseStatusPending
	if strings.TrimSpace(doc.ParseProgress) == "" {
		doc.ParseProgress = "排队中"
	}
	doc.ParseError = ""
	normalizeDocumentSourceDefaults(doc)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO documents (
			id, kb_id, title, file_type, file_size, file_path,
			content_hash, content_md, outline_json, char_count, section_count,
			parse_status, parse_progress, parse_error, parse_engine,
			source_type, source_uri, source_meta_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, '', '[]', 0, 0, ?, ?, '', ?, ?, ?, ?, ?)
	`,
		doc.ID, doc.KBID, doc.Title, doc.FileType, doc.FileSize, doc.FilePath,
		doc.ContentHash, doc.ParseStatus, doc.ParseProgress, doc.ParseEngine,
		doc.SourceType, doc.SourceURI, doc.SourceMetaJSON, now,
	)
	if err != nil {
		return fmt.Errorf("insert pending document: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE knowledge_bases SET updated_at = ? WHERE id = ?`, now, doc.KBID); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateDocumentParseState updates only the lightweight async parse state fields.
func (s *Store) UpdateDocumentParseState(
	ctx context.Context,
	kbID, docID, status, progress, parseErr, engine string,
) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE documents
		SET parse_status = ?, parse_progress = ?, parse_error = ?, parse_engine = ?
		WHERE id = ? AND kb_id = ?
	`, status, progress, parseErr, engine, docID, kbID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListIncompleteDocuments returns all documents still in pending/parsing state for startup recovery.
func (s *Store) ListIncompleteDocuments(ctx context.Context) ([]Document, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE parse_status IN ('pending', 'parsing')
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	docs := make([]Document, 0)
	for rows.Next() {
		var d Document
		var outlineJSON string
		if err := rows.Scan(
			&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
			&d.ContentHash, &outlineJSON, &d.CharCount, &d.SectionCount,
			&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
			&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
		if d.Outline == nil {
			d.Outline = []OutlineItem{}
		}
		normalizeDocumentSourceDefaults(&d)
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// CreateDocumentWithSections atomically persists a document, its structural sections,
// and its FTS5 full-text index entries.
func (s *Store) CreateDocumentWithSections(
	ctx context.Context,
	doc *Document,
	sections []DocSection,
) error {
	now := time.Now().UTC()
	doc.CreatedAt = now
	doc.SectionCount = len(sections)
	if doc.ParseStatus == "" {
		doc.ParseStatus = ParseStatusReady
	}
	normalizeDocumentSourceDefaults(doc)

	outlineJSON, err := json.Marshal(doc.Outline)
	if err != nil {
		return fmt.Errorf("marshal outline: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO documents (
			id, kb_id, title, file_type, file_size, file_path,
			content_hash, content_md, outline_json, char_count, section_count,
			parse_status, parse_progress, parse_error, parse_engine,
			source_type, source_uri, source_meta_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		doc.ID, doc.KBID, doc.Title, doc.FileType, doc.FileSize, doc.FilePath,
		doc.ContentHash, doc.ContentMD, string(outlineJSON), doc.CharCount, doc.SectionCount,
		doc.ParseStatus, doc.ParseProgress, doc.ParseError, doc.ParseEngine,
		doc.SourceType, doc.SourceURI, doc.SourceMetaJSON, now,
	)
	if err != nil {
		return fmt.Errorf("insert document: %w", err)
	}

	secStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections (
			doc_id, kb_id, section_no, heading, level, start_line, end_line, content, char_count
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer secStmt.Close()

	ftsStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections_fts (
			rowid, section_id, doc_id, kb_id, title_tok, heading_tok, body_tok
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer ftsStmt.Close()

	titleTok := TokenizeForIndex(doc.Title)
	for i := range sections {
		sec := &sections[i]
		sec.DocID = doc.ID
		sec.KBID = doc.KBID
		res, err := secStmt.ExecContext(
			ctx,
			sec.DocID, sec.KBID, sec.SectionNo, sec.Heading, sec.Level,
			sec.StartLine, sec.EndLine, sec.Content, sec.CharCount,
		)
		if err != nil {
			return fmt.Errorf("insert section %d: %w", sec.SectionNo, err)
		}
		secID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		sec.ID = secID

		if _, err := ftsStmt.ExecContext(
			ctx,
			secID, secID, doc.ID, doc.KBID,
			titleTok,
			TokenizeForIndex(sec.Heading),
			TokenizeForIndex(sec.Content),
		); err != nil {
			return fmt.Errorf("index fts section %d: %w", sec.SectionNo, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE knowledge_bases SET updated_at = ? WHERE id = ?`, now, doc.KBID); err != nil {
		return err
	}

	return tx.Commit()
}

// UpdateDocumentContentAndSections atomically replaces a document's parsed Markdown,
// outline, sections, and FTS5 index entries while preserving its ID and original raw file.
func (s *Store) UpdateDocumentContentAndSections(
	ctx context.Context,
	doc *Document,
	sections []DocSection,
) error {
	now := time.Now().UTC()
	doc.SectionCount = len(sections)

	outlineJSON, err := json.Marshal(doc.Outline)
	if err != nil {
		return fmt.Errorf("marshal outline: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	doc.ParseStatus = ParseStatusReady
	doc.ParseProgress = ""
	doc.ParseError = ""

	res, err := tx.ExecContext(ctx, `
		UPDATE documents
		SET content_md = ?, outline_json = ?, char_count = ?, section_count = ?,
		    parse_status = 'ready', parse_progress = '', parse_error = '', parse_engine = ?
		WHERE id = ? AND kb_id = ?
	`, doc.ContentMD, string(outlineJSON), doc.CharCount, doc.SectionCount, doc.ParseEngine, doc.ID, doc.KBID)
	if err != nil {
		return fmt.Errorf("update document: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	// Deleting doc_sections automatically removes old doc_sections_fts rows via trigger.
	if _, err := tx.ExecContext(ctx, `DELETE FROM doc_sections WHERE doc_id = ?`, doc.ID); err != nil {
		return fmt.Errorf("clear old sections: %w", err)
	}

	secStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections (
			doc_id, kb_id, section_no, heading, level, start_line, end_line, content, char_count
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer secStmt.Close()

	ftsStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections_fts (
			rowid, section_id, doc_id, kb_id, title_tok, heading_tok, body_tok
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer ftsStmt.Close()

	titleTok := TokenizeForIndex(doc.Title)
	for i := range sections {
		sec := &sections[i]
		sec.DocID = doc.ID
		sec.KBID = doc.KBID
		insRes, err := secStmt.ExecContext(
			ctx,
			sec.DocID, sec.KBID, sec.SectionNo, sec.Heading, sec.Level,
			sec.StartLine, sec.EndLine, sec.Content, sec.CharCount,
		)
		if err != nil {
			return fmt.Errorf("insert section %d: %w", sec.SectionNo, err)
		}
		secID, err := insRes.LastInsertId()
		if err != nil {
			return err
		}
		sec.ID = secID

		if _, err := ftsStmt.ExecContext(
			ctx,
			secID, secID, doc.ID, doc.KBID,
			titleTok,
			TokenizeForIndex(sec.Heading),
			TokenizeForIndex(sec.Content),
		); err != nil {
			return fmt.Errorf("index fts section %d: %w", sec.SectionNo, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE knowledge_bases SET updated_at = ? WHERE id = ?`, now, doc.KBID); err != nil {
		return err
	}

	return tx.Commit()
}

// UpsertDocumentBySourceURI atomically inserts or overwrites a connector-imported document
// matched by (kb_id, source_uri), rebuilding its structural sections and FTS5 index entries.
// Returns updated=true when an existing record was overwritten in place.
func (s *Store) UpsertDocumentBySourceURI(
	ctx context.Context,
	doc *Document,
	sections []DocSection,
) (bool, error) {
	sourceURI := strings.TrimSpace(doc.SourceURI)
	if sourceURI == "" {
		return false, fmt.Errorf("source_uri is required for upsert")
	}
	doc.SourceURI = sourceURI
	normalizeDocumentSourceDefaults(doc)

	existing, err := s.FindDocumentBySourceURI(ctx, doc.KBID, sourceURI)
	if err != nil {
		return false, err
	}
	if existing == nil {
		if err := s.CreateDocumentWithSections(ctx, doc, sections); err != nil {
			return false, err
		}
		return false, nil
	}

	doc.ID = existing.ID
	doc.CreatedAt = existing.CreatedAt
	if err := s.UpdateImportedDocumentContent(ctx, doc, sections); err != nil {
		return false, err
	}
	return true, nil
}

// UpdateImportedDocumentContent atomically updates an imported document's title, hash,
// file metadata, source_meta_json, parsed Markdown, outline, sections, and FTS5 index.
func (s *Store) UpdateImportedDocumentContent(
	ctx context.Context,
	doc *Document,
	sections []DocSection,
) error {
	now := time.Now().UTC()
	doc.SectionCount = len(sections)
	doc.ParseStatus = ParseStatusReady
	doc.ParseProgress = ""
	doc.ParseError = ""
	normalizeDocumentSourceDefaults(doc)

	outlineJSON, err := json.Marshal(doc.Outline)
	if err != nil {
		return fmt.Errorf("marshal outline: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE documents
		SET title = ?, file_type = ?, file_size = ?, file_path = ?, content_hash = ?,
		    content_md = ?, outline_json = ?, char_count = ?, section_count = ?,
		    parse_status = 'ready', parse_progress = '', parse_error = '', parse_engine = ?,
		    source_type = ?, source_uri = ?, source_meta_json = ?
		WHERE id = ? AND kb_id = ?
	`,
		doc.Title, doc.FileType, doc.FileSize, doc.FilePath, doc.ContentHash,
		doc.ContentMD, string(outlineJSON), doc.CharCount, doc.SectionCount, doc.ParseEngine,
		doc.SourceType, doc.SourceURI, doc.SourceMetaJSON,
		doc.ID, doc.KBID,
	)
	if err != nil {
		return fmt.Errorf("update imported document: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	// Deleting doc_sections automatically removes old doc_sections_fts rows via trigger.
	if _, err := tx.ExecContext(ctx, `DELETE FROM doc_sections WHERE doc_id = ?`, doc.ID); err != nil {
		return fmt.Errorf("clear old sections: %w", err)
	}

	secStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections (
			doc_id, kb_id, section_no, heading, level, start_line, end_line, content, char_count
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer secStmt.Close()

	ftsStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO doc_sections_fts (
			rowid, section_id, doc_id, kb_id, title_tok, heading_tok, body_tok
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer ftsStmt.Close()

	titleTok := TokenizeForIndex(doc.Title)
	for i := range sections {
		sec := &sections[i]
		sec.DocID = doc.ID
		sec.KBID = doc.KBID
		insRes, err := secStmt.ExecContext(
			ctx,
			sec.DocID, sec.KBID, sec.SectionNo, sec.Heading, sec.Level,
			sec.StartLine, sec.EndLine, sec.Content, sec.CharCount,
		)
		if err != nil {
			return fmt.Errorf("insert section %d: %w", sec.SectionNo, err)
		}
		secID, err := insRes.LastInsertId()
		if err != nil {
			return err
		}
		sec.ID = secID

		if _, err := ftsStmt.ExecContext(
			ctx,
			secID, secID, doc.ID, doc.KBID,
			titleTok,
			TokenizeForIndex(sec.Heading),
			TokenizeForIndex(sec.Content),
		); err != nil {
			return fmt.Errorf("index fts section %d: %w", sec.SectionNo, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE knowledge_bases SET updated_at = ? WHERE id = ?`, now, doc.KBID); err != nil {
		return err
	}

	return tx.Commit()
}

// ListDocuments returns lightweight metadata + outline for all documents in a KB.
func (s *Store) ListDocuments(ctx context.Context, kbID, q string) ([]Document, error) {
	var b strings.Builder
	b.WriteString(`
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE kb_id = ?
	`)
	args := []any{kbID}
	if q = strings.TrimSpace(q); q != "" {
		b.WriteString(" AND INSTR(LOWER(title), LOWER(?)) > 0")
		args = append(args, q)
	}
	b.WriteString(" ORDER BY created_at DESC")

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	docs := make([]Document, 0)
	for rows.Next() {
		var d Document
		var outlineJSON string
		if err := rows.Scan(
			&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
			&d.ContentHash, &outlineJSON, &d.CharCount, &d.SectionCount,
			&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
			&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
		if d.Outline == nil {
			d.Outline = []OutlineItem{}
		}
		normalizeDocumentSourceDefaults(&d)
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// GetDocument fetches a document (optionally including its full Markdown content).
func (s *Store) GetDocument(ctx context.Context, kbID, docID string, withContent bool) (*Document, error) {
	var d Document
	var outlineJSON string
	var contentMD string

	query := `
		SELECT id, kb_id, title, file_type, file_size, file_path, content_hash,
		       content_md, outline_json, char_count, section_count,
		       parse_status, parse_progress, parse_error, parse_engine,
		       source_type, source_uri, source_meta_json, created_at
		FROM documents
		WHERE id = ?
	`
	args := []any{docID}
	if kbID != "" {
		query += " AND kb_id = ?"
		args = append(args, kbID)
	}

	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&d.ID, &d.KBID, &d.Title, &d.FileType, &d.FileSize, &d.FilePath,
		&d.ContentHash, &contentMD, &outlineJSON, &d.CharCount, &d.SectionCount,
		&d.ParseStatus, &d.ParseProgress, &d.ParseError, &d.ParseEngine,
		&d.SourceType, &d.SourceURI, &d.SourceMetaJSON, &d.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if withContent {
		d.ContentMD = contentMD
	}
	_ = json.Unmarshal([]byte(outlineJSON), &d.Outline)
	if d.Outline == nil {
		d.Outline = []OutlineItem{}
	}
	normalizeDocumentSourceDefaults(&d)
	return &d, nil
}

// DeleteDocument removes a document (and via trigger, its sections and FTS entries)
// and returns its stored file path for disk cleanup.
func (s *Store) DeleteDocument(ctx context.Context, kbID, docID string) (string, error) {
	var filePath string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT file_path FROM documents WHERE id = ? AND kb_id = ?`,
		docID, kbID,
	).Scan(&filePath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}

	if _, err := s.db.ExecContext(ctx, `DELETE FROM documents WHERE id = ? AND kb_id = ?`, docID, kbID); err != nil {
		return "", err
	}
	return filePath, nil
}

// GetSectionsByDoc returns all ordered structural sections for a document.
func (s *Store) GetSectionsByDoc(ctx context.Context, docID string) ([]DocSection, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, doc_id, kb_id, section_no, heading, level, start_line, end_line, content, char_count
		FROM doc_sections
		WHERE doc_id = ?
		ORDER BY section_no ASC
	`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sections := make([]DocSection, 0)
	for rows.Next() {
		var sec DocSection
		if err := rows.Scan(
			&sec.ID, &sec.DocID, &sec.KBID, &sec.SectionNo,
			&sec.Heading, &sec.Level, &sec.StartLine, &sec.EndLine,
			&sec.Content, &sec.CharCount,
		); err != nil {
			return nil, err
		}
		sections = append(sections, sec)
	}
	return sections, rows.Err()
}

// GetSectionWindow returns sections in [sectionNo - window, sectionNo + window] for docID.
// Used directly by the Agent's read_section tool in M2.
func (s *Store) GetSectionWindow(ctx context.Context, docID string, sectionNo, window int) ([]DocSection, error) {
	if window < 0 {
		window = 0
	}
	if window > 3 {
		window = 3
	}
	low := sectionNo - window
	if low < 1 {
		low = 1
	}
	high := sectionNo + window

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, doc_id, kb_id, section_no, heading, level, start_line, end_line, content, char_count
		FROM doc_sections
		WHERE doc_id = ? AND section_no BETWEEN ? AND ?
		ORDER BY section_no ASC
	`, docID, low, high)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sections := make([]DocSection, 0, high-low+1)
	for rows.Next() {
		var sec DocSection
		if err := rows.Scan(
			&sec.ID, &sec.DocID, &sec.KBID, &sec.SectionNo,
			&sec.Heading, &sec.Level, &sec.StartLine, &sec.EndLine,
			&sec.Content, &sec.CharCount,
		); err != nil {
			return nil, err
		}
		sections = append(sections, sec)
	}
	return sections, rows.Err()
}
