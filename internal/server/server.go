package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"payabase/internal/config"
	"payabase/internal/db"
)

// Server wires HTTP routes, middleware, storage, and configuration.
type Server struct {
	cfg    *config.Config
	store  *db.Store
	logger *slog.Logger
	mux    *http.ServeMux
}

// New constructs the HTTP server with all registered API routes.
func New(cfg *config.Config, store *db.Store, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		cfg:    cfg,
		store:  store,
		logger: logger,
		mux:    http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)

	// Knowledge Bases
	s.mux.HandleFunc("GET /api/kbs", s.handleListKBs)
	s.mux.HandleFunc("POST /api/kbs", s.handleCreateKB)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}", s.handleGetKB)
	s.mux.HandleFunc("PUT /api/kbs/{kb_id}", s.handleUpdateKB)
	s.mux.HandleFunc("DELETE /api/kbs/{kb_id}", s.handleDeleteKB)

	// Documents (instant synchronous parse + FTS5 index)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs", s.handleListDocs)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/docs", s.handleUploadDoc)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}", s.handleGetDoc)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}/sections", s.handleGetDocSections)
	s.mux.HandleFunc("DELETE /api/kbs/{kb_id}/docs/{doc_id}", s.handleDeleteDoc)

	// Instant Full-Text Search
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/search", s.handleSearchKB)
}

// Handler returns the root http.Handler wrapped with recovery, logging, CORS, and auth middleware.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.authMiddleware(h)
	h = s.corsMiddleware(h)
	h = s.loggingMiddleware(h)
	h = s.recoverMiddleware(h)
	return h
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]string{
			"status":  "ok",
			"version": "2.0.0",
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeData(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, map[string]any{"data": data})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func isNotFound(err error) bool {
	return errors.Is(err, db.ErrNotFound)
}
