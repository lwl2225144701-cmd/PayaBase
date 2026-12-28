package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"payabase/internal/db"
	"payabase/internal/parser"
)

// ==================== Knowledge Bases ====================

type kbPayload struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) handleListKBs(w http.ResponseWriter, r *http.Request) {
	kbs, err := s.store.ListKBs(r.Context())
	if err != nil {
		s.logger.Error("list kbs failed", "err", err)
		writeError(w, http.StatusInternalServerError, "获取知识库列表失败")
		return
	}
	writeData(w, http.StatusOK, kbs)
}

func (s *Server) handleCreateKB(w http.ResponseWriter, r *http.Request) {
	var req kbPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "知识库名称不能为空")
		return
	}

	kb := &db.KnowledgeBase{
		ID:          uuid.NewString(),
		Name:        req.Name,
		Description: req.Description,
	}
	if err := s.store.CreateKB(r.Context(), kb); err != nil {
		s.logger.Error("create kb failed", "err", err)
		writeError(w, http.StatusInternalServerError, "创建知识库失败")
		return
	}
	writeData(w, http.StatusCreated, kb)
}

func (s *Server) handleGetKB(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	kb, err := s.store.GetKB(r.Context(), kbID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	}
	if err != nil {
		s.logger.Error("get kb failed", "kb_id", kbID, "err", err)
		writeError(w, http.StatusInternalServerError, "获取知识库失败")
		return
	}
	writeData(w, http.StatusOK, kb)
}

func (s *Server) handleUpdateKB(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	var req kbPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "知识库名称不能为空")
		return
	}

	kb, err := s.store.UpdateKB(r.Context(), kbID, req.Name, req.Description)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	}
	if err != nil {
		s.logger.Error("update kb failed", "kb_id", kbID, "err", err)
		writeError(w, http.StatusInternalServerError, "更新知识库失败")
		return
	}
	writeData(w, http.StatusOK, kb)
}

func (s *Server) handleDeleteKB(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	filePaths, err := s.store.DeleteKB(r.Context(), kbID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	}
	if err != nil {
		s.logger.Error("delete kb failed", "kb_id", kbID, "err", err)
		writeError(w, http.StatusInternalServerError, "删除知识库失败")
		return
	}
	// Best-effort cleanup of stored raw files and empty KB directory.
	for _, fp := range filePaths {
		_ = os.Remove(fp)
	}
	_ = os.RemoveAll(filepath.Join(s.cfg.FilesDir, kbID))
	writeData(w, http.StatusOK, map[string]string{"deleted": kbID})
}

// ==================== Documents ====================

func (s *Server) handleListDocs(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	q := r.URL.Query().Get("q")
	docs, err := s.store.ListDocuments(r.Context(), kbID, q)
	if err != nil {
		s.logger.Error("list docs failed", "kb_id", kbID, "err", err)
		writeError(w, http.StatusInternalServerError, "获取文档列表失败")
		return
	}
	writeData(w, http.StatusOK, docs)
}

func (s *Server) handleUploadDoc(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	kbID := r.PathValue("kb_id")
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	// Enforce upload limit (+1MB multipart overhead).
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadSize+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文件过大，单文件上限 %d MB", s.cfg.MaxUploadSize>>20))
			return
		}
		writeError(w, http.StatusBadRequest, "解析上传表单失败")
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少上传文件字段 file")
		return
	}
	defer file.Close()

	filename := filepath.Base(strings.TrimSpace(header.Filename))
	if filename == "" || filename == "." || filename == "/" {
		writeError(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	ext, ok := parser.SupportedExt(filename)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s: .%s", parser.ErrUnsupportedType.Error(), ext))
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, s.cfg.MaxUploadSize+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取上传文件失败")
		return
	}
	if int64(len(data)) > s.cfg.MaxUploadSize {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文件过大，单文件上限 %d MB", s.cfg.MaxUploadSize>>20))
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "上传文件为空")
		return
	}

	// SHA-256 idempotency check within the same KB.
	sum := sha256.Sum256(data)
	contentHash := hex.EncodeToString(sum[:])
	existing, err := s.store.FindDocumentByHash(r.Context(), kbID, contentHash)
	if err != nil {
		s.logger.Error("check duplicate doc failed", "err", err)
		writeError(w, http.StatusInternalServerError, "校验文档重复性失败")
		return
	}
	if existing != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"data": existing,
			"meta": map[string]any{
				"duplicate":  true,
				"latency_ms": time.Since(start).Milliseconds(),
			},
		})
		return
	}

	// Parse document synchronously in pure Go.
	parsed, err := parser.Parse(filename, data)
	if err != nil {
		if errors.Is(err, parser.ErrUnsupportedType) || errors.Is(err, parser.ErrEmptyContent) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Warn("parse doc failed", "filename", filename, "err", err)
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("文档解析失败: %v", err))
		return
	}

	docID := uuid.NewString()
	kbDir := filepath.Join(s.cfg.FilesDir, kbID)
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		s.logger.Error("create kb files dir failed", "err", err)
		writeError(w, http.StatusInternalServerError, "创建文件目录失败")
		return
	}
	storedPath := filepath.Join(kbDir, docID+"."+parsed.FileType)
	if err := os.WriteFile(storedPath, data, 0o644); err != nil {
		s.logger.Error("write file failed", "err", err)
		writeError(w, http.StatusInternalServerError, "保存原文件失败")
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = filename
	}

	doc := &db.Document{
		ID:          docID,
		KBID:        kbID,
		Title:       title,
		FileType:    parsed.FileType,
		FileSize:    int64(len(data)),
		FilePath:    storedPath,
		ContentHash: contentHash,
		ContentMD:   parsed.ContentMD,
		Outline:     parsed.Outline,
		CharCount:   parsed.CharCount,
	}

	if err := s.store.CreateDocumentWithSections(r.Context(), doc, parsed.Sections); err != nil {
		_ = os.Remove(storedPath)
		s.logger.Error("persist document failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "文档入库失败")
		return
	}

	// Omit full content_md in upload response to keep payload compact.
	doc.ContentMD = ""
	writeJSON(w, http.StatusCreated, map[string]any{
		"data": doc,
		"meta": map[string]any{
			"duplicate":  false,
			"latency_ms": time.Since(start).Milliseconds(),
		},
	})
}

func (s *Server) handleGetDoc(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	doc, err := s.store.GetDocument(r.Context(), kbID, docID, true)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	if err != nil {
		s.logger.Error("get doc failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "获取文档失败")
		return
	}
	writeData(w, http.StatusOK, doc)
}

func (s *Server) handleGetDocSections(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	if _, err := s.store.GetDocument(r.Context(), kbID, docID, false); isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询文档失败")
		return
	}

	if rawSecNo := r.URL.Query().Get("section_no"); rawSecNo != "" {
		secNo, err := strconv.Atoi(rawSecNo)
		if err != nil || secNo < 1 {
			writeError(w, http.StatusBadRequest, "无效的 section_no 参数")
			return
		}
		win := 0
		if rawWin := r.URL.Query().Get("window"); rawWin != "" {
			if n, err := strconv.Atoi(rawWin); err == nil && n >= 0 {
				win = n
			}
		}
		sections, err := s.store.GetSectionWindow(r.Context(), docID, secNo, win)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取章节失败")
			return
		}
		writeData(w, http.StatusOK, sections)
		return
	}

	sections, err := s.store.GetSectionsByDoc(r.Context(), docID)
	if err != nil {
		s.logger.Error("get sections failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "获取文档章节失败")
		return
	}
	writeData(w, http.StatusOK, sections)
}

func (s *Server) handleDeleteDoc(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	filePath, err := s.store.DeleteDocument(r.Context(), kbID, docID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	if err != nil {
		s.logger.Error("delete doc failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "删除文档失败")
		return
	}
	if filePath != "" {
		_ = os.Remove(filePath)
	}
	writeData(w, http.StatusOK, map[string]string{"deleted": docID})
}

// ==================== Instant Full-Text Search ====================

type searchRequest struct {
	Query string `json:"query"`
	DocID string `json:"doc_id"`
	Limit int    `json:"limit"`
}

func (s *Server) handleSearchKB(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	kbID := r.PathValue("kb_id")
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	var req searchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		writeError(w, http.StatusBadRequest, "搜索关键词不能为空")
		return
	}
	if req.Limit <= 0 {
		req.Limit = 8
	}

	hits, err := s.store.SearchSections(r.Context(), kbID, strings.TrimSpace(req.DocID), req.Query, req.Limit)
	if err != nil {
		s.logger.Error("search kb failed", "kb_id", kbID, "query", req.Query, "err", err)
		writeError(w, http.StatusInternalServerError, "全文检索失败")
		return
	}
	if hits == nil {
		hits = []db.SearchHit{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"query":      req.Query,
			"kb_id":      kbID,
			"hits":       hits,
			"total":      len(hits),
			"latency_ms": time.Since(start).Milliseconds(),
		},
	})
}
