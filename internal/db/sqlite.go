package db

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"

	"payabase/eval/bench"
	"payabase/eval/trace"
)

//go:embed schema.sql
var schemaSQL string

// Store wraps SQLite persistence and FTS5 search operations.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) a SQLite database at path and applies the schema.
// Pass ":memory:" for ephemeral test databases.
func Open(path string) (*Store, error) {
	dsn := buildDSN(path)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single connection eliminates SQLITE_BUSY contention under WAL while easily
	// serving thousands of local reads/writes per second.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	if err := runMigrations(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	if err := trace.EnsureSchema(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply trace schema: %w", err)
	}
	if err := bench.EnsureSchema(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply eval bench schema: %w", err)
	}

	return &Store{db: sqlDB}, nil
}

func runMigrations(sqlDB *sql.DB) error {
	// Idempotently add scope_meta_json to pre-existing messages tables.
	rows, err := sqlDB.Query(`PRAGMA table_info(messages)`)
	if err != nil {
		return err
	}
	hasScopeMeta := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if scanErr := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); scanErr == nil {
			if name == "scope_meta_json" {
				hasScopeMeta = true
			}
		}
	}
	_ = rows.Close()

	if !hasScopeMeta {
		if _, err := sqlDB.Exec(`ALTER TABLE messages ADD COLUMN scope_meta_json TEXT NOT NULL DEFAULT '{}'`); err != nil {
			return err
		}
	}

	// Idempotently add async parse status columns to pre-existing documents tables.
	docCols := make(map[string]bool)
	dRows, err := sqlDB.Query(`PRAGMA table_info(documents)`)
	if err != nil {
		return err
	}
	for dRows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if scanErr := dRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); scanErr == nil {
			docCols[name] = true
		}
	}
	_ = dRows.Close()

	docMigrations := []struct {
		col string
		ddl string
	}{
		{"parse_status", `ALTER TABLE documents ADD COLUMN parse_status TEXT NOT NULL DEFAULT 'ready'`},
		{"parse_progress", `ALTER TABLE documents ADD COLUMN parse_progress TEXT NOT NULL DEFAULT ''`},
		{"parse_error", `ALTER TABLE documents ADD COLUMN parse_error TEXT NOT NULL DEFAULT ''`},
		{"parse_engine", `ALTER TABLE documents ADD COLUMN parse_engine TEXT NOT NULL DEFAULT ''`},
		{"source_type", `ALTER TABLE documents ADD COLUMN source_type TEXT NOT NULL DEFAULT 'upload'`},
		{"source_uri", `ALTER TABLE documents ADD COLUMN source_uri TEXT NOT NULL DEFAULT ''`},
		{"source_meta_json", `ALTER TABLE documents ADD COLUMN source_meta_json TEXT NOT NULL DEFAULT '{}'`},
	}
	for _, m := range docMigrations {
		if !docCols[m.col] {
			if _, err := sqlDB.Exec(m.ddl); err != nil {
				return err
			}
		}
	}
	if _, err := sqlDB.Exec(`CREATE INDEX IF NOT EXISTS idx_documents_kb_source ON documents(kb_id, source_uri)`); err != nil {
		return err
	}
	return nil
}

func buildDSN(path string) string {
	pragmas := []string{
		"_pragma=foreign_keys(ON)",
		"_pragma=busy_timeout(5000)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=temp_store(MEMORY)",
	}
	if path != ":memory:" && !strings.Contains(path, "mode=memory") {
		pragmas = append(pragmas, "_pragma=journal_mode(WAL)")
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + strings.Join(pragmas, "&")
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// RawDB exposes the underlying connection for feature modules that own their
// own tables (for example eval/trace). Callers must not close it.
func (s *Store) RawDB() *sql.DB {
	return s.db
}
