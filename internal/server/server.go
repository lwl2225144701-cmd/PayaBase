package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"payabase/eval/bench"
	"payabase/eval/trace"
	"payabase/internal/agent"
	"payabase/internal/config"
	"payabase/internal/connector"
	"payabase/internal/db"
	"payabase/internal/llm"
	"payabase/internal/parser"
	"payabase/internal/webui"
)

// ParseFunc parses raw document bytes; overridable via WithParseFunc for deterministic testing.
type ParseFunc func(filename string, data []byte, opts parser.ParseOptions) (*parser.ParsedDocument, error)

// Server wires HTTP routes, middleware, storage, LLM client, and Agent runner.
type Server struct {
	cfg         *config.Config
	store       *db.Store
	logger      *slog.Logger
	llmClient   llm.Client
	ollama      *llm.OllamaDiscoverer
	agent       *agent.Runner
	traces      *trace.Store
	bench       *bench.Service
	parseFn     ParseFunc
	parseWorker *ParseWorker
	connectors  *connector.Registry
	mux         *http.ServeMux
}

// Option customizes Server dependencies (useful for testing).
type Option func(*Server)

func WithLLMClient(c llm.Client) Option {
	return func(s *Server) {
		s.llmClient = c
	}
}

func WithOllamaDiscoverer(d *llm.OllamaDiscoverer) Option {
	return func(s *Server) {
		s.ollama = d
	}
}

func WithParseFunc(fn ParseFunc) Option {
	return func(s *Server) {
		s.parseFn = fn
	}
}

func WithConnectorRegistry(r *connector.Registry) Option {
	return func(s *Server) {
		s.connectors = r
	}
}

// New constructs the HTTP server with all registered API routes and starts the background parse worker.
func New(cfg *config.Config, store *db.Store, logger *slog.Logger, opts ...Option) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		cfg:        cfg,
		store:      store,
		logger:     logger,
		llmClient:  llm.NewHTTPClient(),
		ollama:     llm.NewOllamaDiscoverer(cfg.OllamaBaseURL),
		traces:     trace.NewStore(store.RawDB()),
		parseFn:    parser.ParseWithOptions,
		connectors: connector.NewRegistry(nil),
		mux:        http.NewServeMux(),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.agent = agent.NewRunner(store, s.llmClient)
	s.bench = bench.NewService(bench.NewStore(store.RawDB()), s.runEvalCase, s.runEvalRetrieval)
	s.parseWorker = newParseWorker(s, defaultParseWorkers)
	s.parseWorker.Start()
	s.parseWorker.RecoverIncomplete()
	s.registerRoutes()
	return s
}

// Close gracefully shuts down background workers (such as the async PDF parse pool).
func (s *Server) Close() {
	if s.parseWorker != nil {
		s.parseWorker.Close()
	}
	if s.connectors != nil {
		s.connectors.Close()
	}
}

func (s *Server) parseDoc(filename string, data []byte, opts parser.ParseOptions) (*parser.ParsedDocument, error) {
	if s.parseFn != nil {
		return s.parseFn(filename, data, opts)
	}
	return parser.ParseWithOptions(filename, data, opts)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)

	// Knowledge Bases
	s.mux.HandleFunc("GET /api/kbs", s.handleListKBs)
	s.mux.HandleFunc("POST /api/kbs", s.handleCreateKB)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}", s.handleGetKB)
	s.mux.HandleFunc("PUT /api/kbs/{kb_id}", s.handleUpdateKB)
	s.mux.HandleFunc("DELETE /api/kbs/{kb_id}", s.handleDeleteKB)

	// Documents (sync parse for md/txt/docx, async queue for pdf)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs", s.handleListDocs)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/docs", s.handleUploadDoc)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}", s.handleGetDoc)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}/raw", s.handleGetDocRaw)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}/sections", s.handleGetDocSections)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/docs/{doc_id}/assets/{filename}", s.handleGetDocAsset)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/docs/{doc_id}/reparse", s.handleReparseDoc)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/docs/{doc_id}/sync", s.handleSyncFeishuDoc)
	s.mux.HandleFunc("DELETE /api/kbs/{kb_id}/docs/{doc_id}", s.handleDeleteDoc)

	// Connectors & Feishu Knowledge Base Import
	s.mux.HandleFunc("GET /api/connectors", s.handleListConnectors)
	s.mux.HandleFunc("GET /api/connectors/feishu/status", s.handleFeishuStatus)
	s.mux.HandleFunc("POST /api/connectors/feishu/login", s.handleFeishuLogin)
	s.mux.HandleFunc("POST /api/connectors/feishu/logout", s.handleFeishuLogout)
	s.mux.HandleFunc("GET /api/connectors/feishu/spaces", s.handleFeishuSpaces)
	s.mux.HandleFunc("GET /api/connectors/feishu/spaces/{space_id}/nodes", s.handleFeishuSpaceNodes)
	s.mux.HandleFunc("GET /api/connectors/feishu/search", s.handleFeishuSearch)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/import/feishu", s.handleImportFeishuDocs)

	// Instant Full-Text Search
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/search", s.handleSearchKB)

	// Studio Deliverables (cached verifiable artifacts)
	s.mux.HandleFunc("GET /api/kbs/{kb_id}/deliverables", s.handleListDeliverables)
	s.mux.HandleFunc("POST /api/kbs/{kb_id}/deliverables/{kind}/generate", s.handleGenerateDeliverable)
	s.mux.HandleFunc("DELETE /api/kbs/{kb_id}/deliverables/{kind}", s.handleDeleteDeliverable)

	// Models (Saved custom models + Ollama auto-discovery)
	s.mux.HandleFunc("GET /api/models", s.handleListModels)
	s.mux.HandleFunc("POST /api/models", s.handleCreateModel)
	s.mux.HandleFunc("POST /api/models/test", s.handleTestInlineModel)
	s.mux.HandleFunc("PUT /api/models/{model_id}", s.handleUpdateModel)
	s.mux.HandleFunc("DELETE /api/models/{model_id}", s.handleDeleteModel)
	s.mux.HandleFunc("PUT /api/models/{model_id}/default", s.handleSetDefaultModel)
	s.mux.HandleFunc("POST /api/models/{model_id}/test", s.handleTestSavedModel)

	// Conversations & SSE Streaming Chat
	s.mux.HandleFunc("GET /api/conversations", s.handleListConversations)
	s.mux.HandleFunc("POST /api/conversations", s.handleCreateConversation)
	s.mux.HandleFunc("GET /api/conversations/{conv_id}", s.handleGetConversation)
	s.mux.HandleFunc("PATCH /api/conversations/{conv_id}", s.handleUpdateConversation)
	s.mux.HandleFunc("DELETE /api/conversations/{conv_id}", s.handleDeleteConversation)
	s.mux.HandleFunc("POST /api/conversations/{conv_id}/chat", s.handleChatStream)
	trace.RegisterRoutes(s.mux, s.traces)
	s.bench.RegisterRoutes(s.mux)

	// Embedded Web SPA (serves static UI + client-side route fallback)
	s.mux.Handle("/", webui.Handler())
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
