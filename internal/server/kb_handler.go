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
	if s.parseWorker != nil {
		s.parseWorker.CancelKB(kbID)
	}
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
		// If a previously failed document with identical hash is re-uploaded, reset & re-enqueue instead of locking it in failed dedup.
		if existing.ParseStatus == db.ParseStatusFailed {
			if existing.FilePath != "" {
				_ = os.MkdirAll(filepath.Dir(existing.FilePath), 0o755)
				_ = os.WriteFile(existing.FilePath, data, 0o644)
			}
			if err := s.store.UpdateDocumentParseState(r.Context(), kbID, existing.ID, db.ParseStatusPending, "排队中", "", ""); err != nil {
				s.logger.Error("reset failed doc for retry failed", "doc_id", existing.ID, "err", err)
				writeError(w, http.StatusInternalServerError, "重新排队解析失败")
				return
			}
			existing.ParseStatus = db.ParseStatusPending
			existing.ParseProgress = "排队中"
			existing.ParseError = ""
			existing.ParseEngine = ""
			if s.parseWorker != nil {
				s.parseWorker.Enqueue(ParseJob{KBID: kbID, DocID: existing.ID})
			}
			writeJSON(w, http.StatusAccepted, map[string]any{
				"data": existing,
				"meta": map[string]any{
					"duplicate":  false,
					"retried":    true,
					"queued":     true,
					"latency_ms": time.Since(start).Milliseconds(),
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data": existing,
			"meta": map[string]any{
				"duplicate":  true,
				"latency_ms": time.Since(start).Milliseconds(),
			},
		})
		return
	}

	docID := uuid.NewString()
	kbDir := filepath.Join(s.cfg.FilesDir, kbID)
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		s.logger.Error("create kb files dir failed", "err", err)
		writeError(w, http.StatusInternalServerError, "创建文件目录失败")
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = filename
	}

	// PDFs are persisted as 'pending' and parsed asynchronously by ParseWorker (HTTP 202)
	// so large / scanned / VLM PDFs never block HTTP requests.
	if ext == "pdf" {
		storedPath := filepath.Join(kbDir, docID+".pdf")
		if err := os.WriteFile(storedPath, data, 0o644); err != nil {
			s.logger.Error("write pdf file failed", "err", err)
			writeError(w, http.StatusInternalServerError, "保存原文件失败")
			return
		}
		doc := &db.Document{
			ID:            docID,
			KBID:          kbID,
			Title:         title,
			FileType:      ext,
			FileSize:      int64(len(data)),
			FilePath:      storedPath,
			ContentHash:   contentHash,
			ParseStatus:   db.ParseStatusPending,
			ParseProgress: "排队中",
		}
		if err := s.store.CreatePendingDocument(r.Context(), doc); err != nil {
			_ = os.Remove(storedPath)
			s.logger.Error("persist pending pdf failed", "doc_id", docID, "err", err)
			writeError(w, http.StatusInternalServerError, "文档入库失败")
			return
		}
		if s.parseWorker != nil {
			s.parseWorker.Enqueue(ParseJob{KBID: kbID, DocID: docID})
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"data": doc,
			"meta": map[string]any{
				"duplicate":  false,
				"queued":     true,
				"latency_ms": time.Since(start).Milliseconds(),
			},
		})
		return
	}

	// .md / .txt / .docx stay fast & synchronous (HTTP 201).
	assetPrefix := fmt.Sprintf("/api/kbs/%s/docs/%s/assets", kbID, docID)
	pdfCfg, _, _ := s.resolveEffectivePDFParserConfig(r.Context())

	parsed, err := s.parseDoc(filename, data, parser.ParseOptions{
		Context:        r.Context(),
		AssetURLPrefix: assetPrefix,
		PDFParser:      pdfCfg,
	})
	if err != nil {
		if errors.Is(err, parser.ErrUnsupportedType) || errors.Is(err, parser.ErrEmptyContent) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Warn("parse doc failed", "filename", filename, "err", err)
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("文档解析失败: %v", err))
		return
	}

	storedPath := filepath.Join(kbDir, docID+"."+parsed.FileType)
	if err := os.WriteFile(storedPath, data, 0o644); err != nil {
		s.logger.Error("write file failed", "err", err)
		writeError(w, http.StatusInternalServerError, "保存原文件失败")
		return
	}

	assetsDir := filepath.Join(kbDir, docID+"_assets")
	if len(parsed.Assets) > 0 {
		if err := os.MkdirAll(assetsDir, 0o755); err != nil {
			_ = os.Remove(storedPath)
			s.logger.Error("create doc assets dir failed", "err", err)
			writeError(w, http.StatusInternalServerError, "创建图片资源目录失败")
			return
		}
		for _, asset := range parsed.Assets {
			assetPath := filepath.Join(assetsDir, filepath.Base(asset.Filename))
			if err := os.WriteFile(assetPath, asset.Data, 0o644); err != nil {
				_ = os.Remove(storedPath)
				_ = os.RemoveAll(assetsDir)
				s.logger.Error("write doc asset failed", "asset", asset.Filename, "err", err)
				writeError(w, http.StatusInternalServerError, "保存文档插图失败")
				return
			}
		}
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
		ParseStatus: db.ParseStatusReady,
		ParseEngine: parser.PDFModeBuiltin,
	}

	if err := s.store.CreateDocumentWithSections(r.Context(), doc, parsed.Sections); err != nil {
		_ = os.Remove(storedPath)
		_ = os.RemoveAll(assetsDir)
		s.logger.Error("persist document failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "文档入库失败")
		return
	}

	// Omit full content_md in upload response to keep payload compact.
	doc.ContentMD = ""
	writeJSON(w, http.StatusCreated, map[string]any{
		"data": doc,
		"meta": map[string]any{
			"duplicate":   false,
			"asset_count": len(parsed.Assets),
			"pdf_mode":    pdfCfg.Mode,
			"engine_used": parsed.EngineUsed,
			"auto_note":   parsed.AutoNote,
			"latency_ms":  time.Since(start).Milliseconds(),
		},
	})
}

// handleReparseDoc re-parses an existing document directly from its immutable original
// file on disk. PDFs are queued asynchronously (HTTP 202); other formats re-parse synchronously (HTTP 200).
func (s *Server) handleReparseDoc(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")

	existing, err := s.store.GetDocument(r.Context(), kbID, docID, false)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	if err != nil {
		s.logger.Error("load doc for reparse failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "查询文档失败")
		return
	}

	if _, err := os.Stat(existing.FilePath); err != nil {
		s.logger.Error("stat raw doc file failed", "path", existing.FilePath, "err", err)
		writeError(w, http.StatusNotFound, "未找到原始文档文件，无法重新解析")
		return
	}

	if existing.FileType == "pdf" {
		if err := s.store.UpdateDocumentParseState(r.Context(), kbID, docID, db.ParseStatusPending, "排队中", "", ""); err != nil {
			s.logger.Error("reset pdf state for reparse failed", "doc_id", docID, "err", err)
			writeError(w, http.StatusInternalServerError, "重新排队解析失败")
			return
		}
		existing.ParseStatus = db.ParseStatusPending
		existing.ParseProgress = "排队中"
		existing.ParseError = ""
		existing.ParseEngine = ""
		if s.parseWorker != nil {
			s.parseWorker.Enqueue(ParseJob{KBID: kbID, DocID: docID})
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"data": existing,
			"meta": map[string]any{
				"queued":     true,
				"latency_ms": time.Since(start).Milliseconds(),
			},
		})
		return
	}

	rawBytes, err := os.ReadFile(existing.FilePath)
	if err != nil {
		s.logger.Error("read raw doc file failed", "path", existing.FilePath, "err", err)
		writeError(w, http.StatusNotFound, "未找到原始文档文件，无法重新解析")
		return
	}

	filename := existing.Title
	if !strings.HasSuffix(strings.ToLower(filename), "."+existing.FileType) {
		filename = filename + "." + existing.FileType
	}
	assetPrefix := fmt.Sprintf("/api/kbs/%s/docs/%s/assets", kbID, docID)
	pdfCfg, _, _ := s.resolveEffectivePDFParserConfig(r.Context())

	parsed, err := s.parseDoc(filename, rawBytes, parser.ParseOptions{
		Context:        r.Context(),
		AssetURLPrefix: assetPrefix,
		PDFParser:      pdfCfg,
	})
	if err != nil {
		if errors.Is(err, parser.ErrEmptyContent) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Warn("reparse doc failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("重新解析失败: %v", err))
		return
	}

	kbDir := filepath.Join(s.cfg.FilesDir, kbID)
	assetsDir := filepath.Join(kbDir, docID+"_assets")
	tmpAssetsDir := ""
	if len(parsed.Assets) > 0 {
		tmpAssetsDir = filepath.Join(kbDir, fmt.Sprintf("%s_assets_tmp_%s", docID, uuid.NewString()[:8]))
		if err := os.MkdirAll(tmpAssetsDir, 0o755); err != nil {
			writeError(w, http.StatusInternalServerError, "创建临时图片资源目录失败")
			return
		}
		for _, asset := range parsed.Assets {
			assetPath := filepath.Join(tmpAssetsDir, filepath.Base(asset.Filename))
			if err := os.WriteFile(assetPath, asset.Data, 0o644); err != nil {
				_ = os.RemoveAll(tmpAssetsDir)
				writeError(w, http.StatusInternalServerError, "写入文档插图失败")
				return
			}
		}
	}

	// Swap staged assets into place before committing ready state to SQLite (with rollback
	// on DB failure) so the instant the frontend observes updated content, new assets exist.
	backupDir := filepath.Join(kbDir, fmt.Sprintf("%s_assets_old_%s", docID, uuid.NewString()[:8]))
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
			s.logger.Error("swap reparsed assets dir failed", "doc_id", docID, "err", err)
			writeError(w, http.StatusInternalServerError, "替换文档插图目录失败")
			return
		}
	}

	existing.ContentMD = parsed.ContentMD
	existing.Outline = parsed.Outline
	existing.CharCount = parsed.CharCount
	existing.SectionCount = len(parsed.Sections)
	existing.ParseEngine = parsed.EngineUsed
	if existing.ParseEngine == "" {
		existing.ParseEngine = parser.PDFModeBuiltin
	}
	if err := s.store.UpdateDocumentContentAndSections(r.Context(), existing, parsed.Sections); err != nil {
		_ = os.RemoveAll(assetsDir)
		if hadOld {
			_ = os.Rename(backupDir, assetsDir)
		}
		s.logger.Error("update reparsed document failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "更新文档索引失败")
		return
	}
	if hadOld {
		_ = os.RemoveAll(backupDir)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data": existing,
		"meta": map[string]any{
			"asset_count": len(parsed.Assets),
			"pdf_mode":    pdfCfg.Mode,
			"engine_used": parsed.EngineUsed,
			"auto_note":   parsed.AutoNote,
			"latency_ms":  time.Since(start).Milliseconds(),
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

func (s *Server) handleGetDocRaw(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	existing, err := s.store.GetDocument(r.Context(), kbID, docID, false)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	if err != nil {
		s.logger.Error("get raw doc metadata failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "查询文档失败")
		return
	}
	if strings.TrimSpace(existing.FilePath) == "" {
		writeError(w, http.StatusNotFound, "未找到原始文档文件")
		return
	}

	f, err := os.Open(existing.FilePath)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "未找到原始文档文件")
		return
	}
	if err != nil {
		s.logger.Error("open raw doc file failed", "path", existing.FilePath, "err", err)
		writeError(w, http.StatusInternalServerError, "读取原始文档文件失败")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取原始文档信息失败")
		return
	}

	contentType := "application/octet-stream"
	disposition := "inline"
	switch strings.ToLower(existing.FileType) {
	case "pdf":
		contentType = "application/pdf"
		disposition = "inline"
	case "md":
		contentType = "text/markdown; charset=utf-8"
		disposition = "inline"
	case "txt":
		contentType = "text/plain; charset=utf-8"
		disposition = "inline"
	case "docx":
		contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		disposition = "attachment"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(existing.FilePath), info.ModTime(), f)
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

func (s *Server) handleGetDocAsset(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	rawName := r.PathValue("filename")

	if !isSafeAssetFilename(rawName) {
		writeError(w, http.StatusBadRequest, "无效的资源文件名")
		return
	}
	if _, err := s.store.GetDocument(r.Context(), kbID, docID, false); isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询文档失败")
		return
	}

	assetPath := filepath.Join(s.cfg.FilesDir, kbID, docID+"_assets", rawName)
	data, err := os.ReadFile(assetPath)
	if errors.Is(err, os.ErrNotExist) {
		// Also support connector-localized assets stored under data/files/<kb_id>/<doc_id>/assets/.
		altPath := filepath.Join(s.cfg.FilesDir, kbID, docID, "assets", rawName)
		data, err = os.ReadFile(altPath)
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "图片资源不存在")
			return
		}
		assetPath = altPath
	}
	if err != nil {
		s.logger.Error("read doc asset failed", "path", assetPath, "err", err)
		writeError(w, http.StatusInternalServerError, "读取图片资源失败")
		return
	}

	contentType := "application/octet-stream"
	ext := strings.ToLower(filepath.Ext(rawName))
	switch ext {
	case ".png":
		contentType = "image/png"
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
	case ".gif":
		contentType = "image/gif"
	case ".webp":
		contentType = "image/webp"
	case ".svg":
		contentType = "image/svg+xml"
	}
	sum := sha256.Sum256(data)
	etag := fmt.Sprintf("\"%x\"", sum[:12])
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if ext == ".svg" {
		// Prevent stored XSS if an uploaded SVG contains inline <script> and is opened directly.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	} else {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
	}
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func isSafeAssetFilename(name string) bool {
	if name == "" || len(name) > 128 || name != filepath.Base(name) {
		return false
	}
	if strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !ok {
			return false
		}
	}
	return true
}

func (s *Server) handleDeleteDoc(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")
	if s.parseWorker != nil {
		s.parseWorker.CancelDoc(docID)
	}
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
	_ = os.RemoveAll(filepath.Join(s.cfg.FilesDir, kbID, docID+"_assets"))
	_ = os.RemoveAll(filepath.Join(s.cfg.FilesDir, kbID, docID))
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
