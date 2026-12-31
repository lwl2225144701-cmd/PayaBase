package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"payabase/internal/db"
	"payabase/internal/parser"
)

const defaultParseWorkers = 2

// ParseJob identifies a document queued for asynchronous background parsing.
type ParseJob struct {
	KBID  string
	DocID string
}

// ParseWorker runs a lightweight pure-Go goroutine pool backed by SQLite state persistence.
type ParseWorker struct {
	srv     *Server
	workers int

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu            sync.Mutex
	queue         []ParseJob
	queued        map[string]struct{}
	running       map[string]struct{}
	activeCancels map[string]context.CancelFunc
	activeKB      map[string]string
	closed        bool
	notify        chan struct{}
}

func newParseWorker(srv *Server, workers int) *ParseWorker {
	if workers <= 0 {
		workers = defaultParseWorkers
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &ParseWorker{
		srv:           srv,
		workers:       workers,
		ctx:           ctx,
		cancel:        cancel,
		queued:        make(map[string]struct{}),
		running:       make(map[string]struct{}),
		activeCancels: make(map[string]context.CancelFunc),
		activeKB:      make(map[string]string),
		notify:        make(chan struct{}, 1),
	}
}

// Start launches the fixed-size worker goroutine pool.
func (w *ParseWorker) Start() {
	for i := 0; i < w.workers; i++ {
		w.wg.Add(1)
		go w.loop(i + 1)
	}
}

// RecoverIncomplete re-enqueues any documents left in pending/parsing state from a prior run.
func (w *ParseWorker) RecoverIncomplete() {
	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	defer cancel()
	docs, err := w.srv.store.ListIncompleteDocuments(ctx)
	if err != nil {
		w.srv.logger.Warn("recover incomplete parse docs failed", "err", err)
		return
	}
	for _, d := range docs {
		_ = w.srv.store.UpdateDocumentParseState(ctx, d.KBID, d.ID, db.ParseStatusPending, "恢复排队中", "", "")
		w.Enqueue(ParseJob{KBID: d.KBID, DocID: d.ID})
	}
	if len(docs) > 0 {
		w.srv.logger.Info("recovered incomplete document parse jobs", "count", len(docs))
	}
}

// Enqueue adds a document to the FIFO background parse queue without blocking.
// Duplicate enqueues for an already queued or running docID are safely ignored.
func (w *ParseWorker) Enqueue(job ParseJob) bool {
	if job.KBID == "" || job.DocID == "" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	if _, ok := w.queued[job.DocID]; ok {
		return false
	}
	if _, ok := w.running[job.DocID]; ok {
		return false
	}
	w.queue = append(w.queue, job)
	w.queued[job.DocID] = struct{}{}
	select {
	case w.notify <- struct{}{}:
	default:
	}
	return true
}

// CancelDoc aborts an in-flight parse task or removes a queued job for a deleted document.
func (w *ParseWorker) CancelDoc(docID string) {
	if docID == "" {
		return
	}
	w.mu.Lock()
	if _, ok := w.queued[docID]; ok {
		delete(w.queued, docID)
		filtered := w.queue[:0]
		for _, j := range w.queue {
			if j.DocID != docID {
				filtered = append(filtered, j)
			}
		}
		w.queue = filtered
	}
	cancelFn := w.activeCancels[docID]
	w.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
}

// CancelKB aborts all queued and running parse jobs belonging to a deleted knowledge base.
func (w *ParseWorker) CancelKB(kbID string) {
	if kbID == "" {
		return
	}
	var cancels []context.CancelFunc
	w.mu.Lock()
	filtered := w.queue[:0]
	for _, j := range w.queue {
		if j.KBID == kbID {
			delete(w.queued, j.DocID)
		} else {
			filtered = append(filtered, j)
		}
	}
	w.queue = filtered
	for docID, jKB := range w.activeKB {
		if jKB == kbID {
			if fn := w.activeCancels[docID]; fn != nil {
				cancels = append(cancels, fn)
			}
		}
	}
	w.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
}

// Close gracefully stops the worker pool and waits for active jobs to wind down.
func (w *ParseWorker) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.mu.Unlock()

	w.cancel()
	w.wg.Wait()
}

func (w *ParseWorker) nextJob() (ParseJob, bool) {
	for {
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			return ParseJob{}, false
		}
		if len(w.queue) > 0 {
			job := w.queue[0]
			w.queue = w.queue[1:]
			delete(w.queued, job.DocID)
			w.running[job.DocID] = struct{}{}
			w.mu.Unlock()
			return job, true
		}
		w.mu.Unlock()

		select {
		case <-w.ctx.Done():
			return ParseJob{}, false
		case <-w.notify:
		}
	}
}

func (w *ParseWorker) loop(workerID int) {
	defer w.wg.Done()
	for {
		job, ok := w.nextJob()
		if !ok {
			return
		}
		w.runJob(workerID, job)
	}
}

func (w *ParseWorker) runJob(workerID int, job ParseJob) {
	jobCtx, jobCancel := context.WithCancel(w.ctx)
	w.mu.Lock()
	w.activeCancels[job.DocID] = jobCancel
	w.activeKB[job.DocID] = job.KBID
	w.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			w.srv.logger.Error("parse worker recovered panic", "worker", workerID, "doc_id", job.DocID, "panic", r)
			if w.ctx.Err() == nil {
				_ = w.srv.store.UpdateDocumentParseState(
					context.Background(),
					job.KBID, job.DocID,
					db.ParseStatusFailed, "", "文档解析发生内部异常，请重试", "",
				)
			}
		}
		jobCancel()
		w.mu.Lock()
		delete(w.running, job.DocID)
		delete(w.activeCancels, job.DocID)
		delete(w.activeKB, job.DocID)
		w.mu.Unlock()
	}()

	// Load document record; exit quietly if already deleted before starting.
	doc, err := w.srv.store.GetDocument(jobCtx, job.KBID, job.DocID, false)
	if errors.Is(err, db.ErrNotFound) {
		return
	}
	if err != nil {
		if w.ctx.Err() != nil {
			return
		}
		w.srv.logger.Error("parse worker load doc failed", "doc_id", job.DocID, "err", err)
		return
	}

	if err := w.srv.store.UpdateDocumentParseState(jobCtx, job.KBID, job.DocID, db.ParseStatusParsing, "正在读取文件", "", ""); errors.Is(err, db.ErrNotFound) {
		return
	}

	rawBytes, err := os.ReadFile(doc.FilePath)
	if err != nil {
		if w.ctx.Err() != nil || jobCtx.Err() != nil {
			return
		}
		_ = w.srv.store.UpdateDocumentParseState(
			context.Background(),
			job.KBID, job.DocID,
			db.ParseStatusFailed, "", "未找到原始文档文件，无法解析", "",
		)
		return
	}

	filename := doc.Title
	if !strings.HasSuffix(strings.ToLower(filename), "."+doc.FileType) {
		filename = filename + "." + doc.FileType
	}
	assetPrefix := fmt.Sprintf("/api/kbs/%s/docs/%s/assets", job.KBID, job.DocID)
	pdfCfg, _, _ := w.srv.resolveEffectivePDFParserConfig(jobCtx)

	// Guard progress monotonicity within each phase while allowing smooth phase transitions
	// (e.g. "正在解析第 15/15 页" -> "正在理解第 1/7 张图示" -> "正在写入索引").
	var progMu sync.Mutex
	lastPhase := ""
	maxDone := -1
	onProgress := func(done, total int, stage string) {
		if jobCtx.Err() != nil || strings.TrimSpace(stage) == "" {
			return
		}
		phase := progressStagePhase(stage)
		progMu.Lock()
		if phase != lastPhase {
			lastPhase = phase
			maxDone = -1
		}
		if total > 0 {
			if done < maxDone {
				progMu.Unlock()
				return
			}
			maxDone = done
		}
		progMu.Unlock()
		_ = w.srv.store.UpdateDocumentParseState(jobCtx, job.KBID, job.DocID, db.ParseStatusParsing, stage, "", "")
	}

	parsed, parseErr := w.srv.parseDoc(filename, rawBytes, parser.ParseOptions{
		Context:        jobCtx,
		AssetURLPrefix: assetPrefix,
		PDFParser:      pdfCfg,
		OnProgress:     onProgress,
	})

	// If server is shutting down, keep current pending/parsing state for next startup recovery.
	if w.ctx.Err() != nil {
		return
	}

	// If doc was canceled/deleted mid-parse, exit cleanly without leaving residue.
	if jobCtx.Err() != nil {
		w.cleanupIfDeleted(job.KBID, job.DocID, "")
		return
	}

	if parseErr != nil {
		errText := formatFriendlyParseError(parseErr)
		if updErr := w.srv.store.UpdateDocumentParseState(
			context.Background(),
			job.KBID, job.DocID,
			db.ParseStatusFailed, "", errText, "",
		); updErr != nil && !errors.Is(updErr, db.ErrNotFound) {
			w.srv.logger.Error("mark document parse failed error", "doc_id", job.DocID, "err", updErr)
		}
		return
	}

	// Race protection: confirm document still exists before staging assets and writing DB.
	if _, checkErr := w.srv.store.GetDocument(context.Background(), job.KBID, job.DocID, false); errors.Is(checkErr, db.ErrNotFound) {
		w.cleanupIfDeleted(job.KBID, job.DocID, "")
		return
	}

	kbDir := filepath.Join(w.srv.cfg.FilesDir, job.KBID)
	assetsDir := filepath.Join(kbDir, job.DocID+"_assets")
	tmpAssetsDir := ""
	if len(parsed.Assets) > 0 {
		tmpAssetsDir = filepath.Join(kbDir, fmt.Sprintf("%s_assets_tmp_%s", job.DocID, uuid.NewString()[:8]))
		if err := os.MkdirAll(tmpAssetsDir, 0o755); err != nil {
			_ = w.srv.store.UpdateDocumentParseState(
				context.Background(),
				job.KBID, job.DocID,
				db.ParseStatusFailed, "", "创建临时图片资源目录失败", "",
			)
			return
		}
		for _, asset := range parsed.Assets {
			assetPath := filepath.Join(tmpAssetsDir, filepath.Base(asset.Filename))
			if err := os.WriteFile(assetPath, asset.Data, 0o644); err != nil {
				_ = os.RemoveAll(tmpAssetsDir)
				_ = w.srv.store.UpdateDocumentParseState(
					context.Background(),
					job.KBID, job.DocID,
					db.ParseStatusFailed, "", "保存文档插图失败", "",
				)
				return
			}
		}
	}

	doc.ContentMD = parsed.ContentMD
	doc.Outline = parsed.Outline
	doc.CharCount = parsed.CharCount
	doc.SectionCount = len(parsed.Sections)
	doc.ParseEngine = parsed.EngineUsed
	if doc.ParseEngine == "" {
		doc.ParseEngine = parser.PDFModeBuiltin
	}

	_ = w.srv.store.UpdateDocumentParseState(jobCtx, job.KBID, job.DocID, db.ParseStatusParsing, "正在写入索引", "", "")

	// Swap staged assets into place before committing parse_status='ready' (with rollback
	// on DB failure) so frontend polling never observes 'ready' while old PNGs are still on disk.
	backupDir := filepath.Join(kbDir, fmt.Sprintf("%s_assets_old_%s", job.DocID, uuid.NewString()[:8]))
	hadOld := false
	if _, statErr := os.Stat(assetsDir); statErr == nil {
		if err := os.Rename(assetsDir, backupDir); err == nil {
			hadOld = true
		}
	}
	if tmpAssetsDir != "" {
		if err := os.Rename(tmpAssetsDir, assetsDir); err != nil {
			if hadOld {
				_ = os.Rename(backupDir, assetsDir)
			}
			_ = os.RemoveAll(tmpAssetsDir)
			w.srv.logger.Error("swap async parsed assets dir failed", "doc_id", job.DocID, "err", err)
			_ = w.srv.store.UpdateDocumentParseState(
				context.Background(),
				job.KBID, job.DocID,
				db.ParseStatusFailed, "", "替换文档插图目录失败，请重试", "",
			)
			return
		}
	}

	if err := w.srv.store.UpdateDocumentContentAndSections(context.Background(), doc, parsed.Sections); err != nil {
		_ = os.RemoveAll(assetsDir)
		if hadOld {
			_ = os.Rename(backupDir, assetsDir)
		}
		if errors.Is(err, db.ErrNotFound) {
			// Document was deleted concurrently right before commit -> ensure zero asset residue.
			w.cleanupIfDeleted(job.KBID, job.DocID, "")
			return
		}
		w.srv.logger.Error("commit async parsed document failed", "doc_id", job.DocID, "err", err)
		_ = w.srv.store.UpdateDocumentParseState(
			context.Background(),
			job.KBID, job.DocID,
			db.ParseStatusFailed, "", "文档索引入库失败，请重试", "",
		)
		return
	}
	if hadOld {
		_ = os.RemoveAll(backupDir)
	}

	// Final safety check in case delete raced between commit and cleanup.
	if _, checkErr := w.srv.store.GetDocument(context.Background(), job.KBID, job.DocID, false); errors.Is(checkErr, db.ErrNotFound) {
		w.cleanupIfDeleted(job.KBID, job.DocID, "")
	}
}

func (w *ParseWorker) cleanupIfDeleted(kbID, docID, tmpAssetsDir string) {
	if tmpAssetsDir != "" {
		_ = os.RemoveAll(tmpAssetsDir)
	}
	kbDir := filepath.Join(w.srv.cfg.FilesDir, kbID)
	_ = os.RemoveAll(filepath.Join(kbDir, docID+"_assets"))
}

func formatFriendlyParseError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if errors.Is(err, parser.ErrEmptyContent) || errors.Is(err, parser.ErrUnsupportedType) {
		return msg
	}
	if strings.HasPrefix(msg, "文档解析失败") {
		return msg
	}
	return "文档解析失败: " + msg
}

func progressStagePhase(stage string) string {
	switch {
	case strings.Contains(stage, "视觉解析"):
		return "vlm_pages"
	case strings.Contains(stage, "理解第"):
		return "caption_images"
	case strings.Contains(stage, "解析第"):
		return "parse_pages"
	case strings.Contains(stage, "写入索引"):
		return "index"
	case strings.Contains(stage, "读取文件"):
		return "read"
	default:
		return strings.TrimSpace(stage)
	}
}
