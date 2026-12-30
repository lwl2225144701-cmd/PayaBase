package bench

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

//go:embed schema.sql
var schemaSQL string

func EnsureSchema(db *sql.DB) error {
	if _, err := db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("apply eval bench schema: %w", err)
	}
	return nil
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) UpsertDataset(ctx context.Context, d *Dataset) error {
	if d.Name == "" {
		return errors.New("dataset name is required")
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	if d.Cases == nil {
		d.Cases = []EvalCase{}
	}
	for i := range d.Cases {
		if d.Cases[i].ID == "" {
			d.Cases[i].ID = fmt.Sprintf("%s_c%d", d.ID, i+1)
		}
		if d.Cases[i].Code == "" {
			d.Cases[i].Code = fmt.Sprintf("#%02d", i+1)
		}
		if d.Cases[i].Type == "" {
			d.Cases[i].Type = "Fact"
		}
		if d.Cases[i].ExpectedBehavior == "" {
			d.Cases[i].ExpectedBehavior = "answer"
		}
	}
	raw, err := json.Marshal(d.Cases)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO eval_datasets (id, name, description, kb_id, cases_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, description = excluded.description, kb_id = excluded.kb_id,
			cases_json = excluded.cases_json, updated_at = excluded.updated_at
	`, d.ID, d.Name, d.Description, d.KBID, string(raw), d.CreatedAt, d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("upsert eval dataset: %w", err)
	}
	return nil
}

func (s *Store) ListDatasets(ctx context.Context) ([]Dataset, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, description, kb_id, cases_json, created_at, updated_at
		FROM eval_datasets ORDER BY updated_at DESC, rowid DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Dataset, 0)
	for rows.Next() {
		var d Dataset
		var raw string
		if err := rows.Scan(&d.ID, &d.Name, &d.Description, &d.KBID, &raw, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &d.Cases)
		if d.Cases == nil {
			d.Cases = []EvalCase{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetDataset(ctx context.Context, id string) (*Dataset, error) {
	var d Dataset
	var raw string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, description, kb_id, cases_json, created_at, updated_at
		FROM eval_datasets WHERE id = ?
	`, id).Scan(&d.ID, &d.Name, &d.Description, &d.KBID, &raw, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(raw), &d.Cases)
	if d.Cases == nil {
		d.Cases = []EvalCase{}
	}
	return &d, nil
}

func (s *Store) InsertRun(ctx context.Context, run *Run) error {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	if run.Items == nil {
		run.Items = []RunItem{}
	}
	metricsJSON, err := json.Marshal(run.Metrics)
	if err != nil {
		return err
	}
	itemsJSON, err := json.Marshal(run.Items)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO eval_runs (id, dataset_id, dataset_name, kb_id, model_id, model_label, status, error, metrics_json, items_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, run.ID, run.DatasetID, run.DatasetName, run.KBID, run.ModelID, run.ModelLabel, run.Status, run.Error, string(metricsJSON), string(itemsJSON), run.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert eval run: %w", err)
	}
	return nil
}

const runSelect = `SELECT id, dataset_id, dataset_name, kb_id, model_id, model_label, status, error, metrics_json, items_json, created_at FROM eval_runs`

func scanRun(scanner interface{ Scan(...any) error }) (*Run, error) {
	var r Run
	var metricsJSON, itemsJSON string
	if err := scanner.Scan(&r.ID, &r.DatasetID, &r.DatasetName, &r.KBID, &r.ModelID, &r.ModelLabel, &r.Status, &r.Error, &metricsJSON, &itemsJSON, &r.CreatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(metricsJSON), &r.Metrics)
	_ = json.Unmarshal([]byte(itemsJSON), &r.Items)
	if r.Items == nil {
		r.Items = []RunItem{}
	}
	return &r, nil
}

func (s *Store) ListRuns(ctx context.Context, datasetID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	q := runSelect
	var args []any
	if datasetID != "" {
		q += " WHERE dataset_id = ?"
		args = append(args, datasetID)
	}
	q += " ORDER BY created_at DESC, rowid DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0)
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) GetRun(ctx context.Context, id string) (*Run, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, runSelect+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sql.ErrNoRows
	}
	return r, err
}
