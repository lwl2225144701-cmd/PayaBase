package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"payabase/internal/connector"
	"payabase/internal/db"
	"payabase/internal/parser"
)

const maxFeishuBatchImport = 50

// ==================== Connector Registry & Feishu Auth ====================

func (s *Server) handleListConnectors(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.connectors.List(r.Context()))
}

func (s *Server) handleFeishuStatus(w http.ResponseWriter, r *http.Request) {
	feishu := s.connectors.Feishu()
	status := feishu.Status(r.Context())
	if sessionID := strings.TrimSpace(r.URL.Query().Get("session_id")); sessionID != "" {
		if sess := feishu.GetLoginSession(sessionID); sess != nil {
			if status.LoggedIn && sess.Status == "pending" {
				sess.Status = "completed"
			}
			status.LoginSession = sess
		}
	}
	writeData(w, http.StatusOK, status)
}

func (s *Server) handleFeishuLogin(w http.ResponseWriter, r *http.Request) {
	sess, err := s.connectors.Feishu().StartLogin(r.Context())
	if err != nil {
		if errors.Is(err, connector.ErrCLINotInstalled) {
			writeError(w, http.StatusPreconditionFailed, err.Error())
			return
		}
		s.logger.Warn("start feishu login failed", "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeData(w, http.StatusOK, sess)
}

func (s *Server) handleFeishuLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.connectors.Feishu().Logout(r.Context()); err != nil {
		if errors.Is(err, connector.ErrCLINotInstalled) {
			writeError(w, http.StatusPreconditionFailed, err.Error())
			return
		}
		s.logger.Warn("feishu logout failed", "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeData(w, http.StatusOK, map[string]any{"logged_out": true})
}

// ==================== Feishu Wiki Browsing & Search ====================

func (s *Server) handleFeishuSpaces(w http.ResponseWriter, r *http.Request) {
	spaces, err := s.connectors.Feishu().ListSpaces(r.Context())
	if err != nil {
		s.writeConnectorError(w, "list feishu spaces", err)
		return
	}
	writeData(w, http.StatusOK, spaces)
}

func (s *Server) handleFeishuSpaceNodes(w http.ResponseWriter, r *http.Request) {
	spaceID := strings.TrimSpace(r.PathValue("space_id"))
	if spaceID == "" {
		writeError(w, http.StatusBadRequest, "缺少知识空间 ID")
		return
	}
	parentToken := strings.TrimSpace(r.URL.Query().Get("parent_node_token"))
	kbID := strings.TrimSpace(r.URL.Query().Get("kb_id"))
	spaceName := strings.TrimSpace(r.URL.Query().Get("space_name"))

	nodes, err := s.connectors.Feishu().ListSpaceNodes(r.Context(), spaceID, parentToken)
	if err != nil {
		s.writeConnectorError(w, "list feishu nodes", err)
		return
	}
	if spaceName != "" {
		for i := range nodes {
			if nodes[i].SpaceName == "" {
				nodes[i].SpaceName = spaceName
			}
		}
	}
	if kbID != "" {
		s.annotateFeishuNodesWithKB(r.Context(), kbID, nodes)
	}
	writeData(w, http.StatusOK, nodes)
}

func (s *Server) handleFeishuSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	kbID := strings.TrimSpace(r.URL.Query().Get("kb_id"))
	if q == "" {
		writeData(w, http.StatusOK, []connector.FeishuNode{})
		return
	}

	nodes, err := s.connectors.Feishu().SearchDocs(r.Context(), q)
	if err != nil {
		s.writeConnectorError(w, "search feishu docs", err)
		return
	}
	if kbID != "" {
		s.annotateFeishuNodesWithKB(r.Context(), kbID, nodes)
	}
	writeData(w, http.StatusOK, nodes)
}

func (s *Server) annotateFeishuNodesWithKB(ctx context.Context, kbID string, nodes []connector.FeishuNode) {
	if len(nodes) == 0 {
		return
	}
	docs, err := s.store.ListDocumentsBySourceType(ctx, kbID, db.SourceTypeFeishu)
	if err != nil || len(docs) == 0 {
		return
	}

	type importedInfo struct {
		doc  db.Document
		meta connector.FeishuSourceMeta
	}
	byURI := make(map[string]importedInfo, len(docs))
	byNodeToken := make(map[string]importedInfo, len(docs))
	byObjToken := make(map[string]importedInfo, len(docs))

	for _, d := range docs {
		meta := connector.ParseFeishuSourceMeta(d.SourceMetaJSON)
		info := importedInfo{doc: d, meta: meta}
		if d.SourceURI != "" {
			byURI[d.SourceURI] = info
		}
		if meta.NodeToken != "" {
			byNodeToken[meta.NodeToken] = info
		}
		if meta.ObjToken != "" {
			byObjToken[meta.ObjToken] = info
		}
	}

	for i := range nodes {
		n := &nodes[i]
		var match importedInfo
		var ok bool
		if n.SourceURI != "" {
			match, ok = byURI[n.SourceURI]
		}
		if !ok && n.NodeToken != "" {
			match, ok = byNodeToken[n.NodeToken]
		}
		if !ok && n.ObjToken != "" {
			match, ok = byObjToken[n.ObjToken]
		}
		if !ok {
			continue
		}
		n.Imported = true
		n.LocalDocID = match.doc.ID
		n.LocalRevisionID = match.meta.RevisionID
		n.HasUpdate = detectNodeHasUpdate(n, match.meta)
	}
}

func detectNodeHasUpdate(node *connector.FeishuNode, localMeta connector.FeishuSourceMeta) bool {
	if node.RevisionID > 0 && localMeta.RevisionID > 0 && node.RevisionID > localMeta.RevisionID {
		return true
	}
	if node.UpdatedAt != "" && localMeta.SyncedAt != "" {
		remoteT, err1 := time.Parse(time.RFC3339, node.UpdatedAt)
		localT, err2 := time.Parse(time.RFC3339, localMeta.SyncedAt)
		if err1 == nil && err2 == nil && remoteT.After(localT.Add(5*time.Second)) {
			return true
		}
	}
	return false
}

// ==================== Batch Import & Single-Doc Incremental Sync ====================

type feishuImportItemRequest struct {
	NodeToken string `json:"node_token"`
	ObjToken  string `json:"obj_token"`
	ObjType   string `json:"obj_type"`
	Title     string `json:"title"`
	SpaceID   string `json:"space_id"`
	SpaceName string `json:"space_name"`
	WebURL    string `json:"web_url"`
	SourceURI string `json:"source_uri"`
}

type feishuImportRequest struct {
	Items []feishuImportItemRequest `json:"items"`
}

type feishuImportItemResult struct {
	SourceURI  string       `json:"source_uri"`
	Title      string       `json:"title"`
	Status     string       `json:"status"` // imported | updated | failed
	RevisionID int          `json:"revision_id,omitempty"`
	AssetCount int          `json:"asset_count,omitempty"`
	Document   *db.Document `json:"document,omitempty"`
	Error      string       `json:"error,omitempty"`
}

func (s *Server) handleImportFeishuDocs(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	kbID := r.PathValue("kb_id")
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	var req feishuImportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "请至少选择一篇飞书文档")
		return
	}
	if len(req.Items) > maxFeishuBatchImport {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("单次最多导入 %d 篇飞书文档", maxFeishuBatchImport))
		return
	}

	results := make([]feishuImportItemResult, 0, len(req.Items))
	importedCount := 0
	updatedCount := 0
	failedCount := 0

	for _, item := range req.Items {
		res := s.importSingleFeishuDoc(r.Context(), kbID, item)
		switch res.Status {
		case "imported":
			importedCount++
		case "updated":
			updatedCount++
		default:
			failedCount++
		}
		results = append(results, res)
	}

	writeData(w, http.StatusOK, map[string]any{
		"imported":   importedCount,
		"updated":    updatedCount,
		"failed":     failedCount,
		"items":      results,
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

func (s *Server) importSingleFeishuDoc(
	ctx context.Context,
	kbID string,
	item feishuImportItemRequest,
) feishuImportItemResult {
	nodeToken := strings.TrimSpace(item.NodeToken)
	objToken := strings.TrimSpace(item.ObjToken)
	sourceURI := strings.TrimSpace(item.SourceURI)
	if sourceURI == "" {
		entity := "wiki"
		if nodeToken == "" || strings.Contains(item.WebURL, "/docx/") {
			entity = "docx"
		}
		sourceURI = connector.BuildFeishuSourceURI(entity, nodeToken, objToken)
	}
	title := strings.TrimSpace(item.Title)

	fetchToken := nodeToken
	if fetchToken == "" {
		fetchToken = objToken
	}
	if fetchToken == "" {
		fetchToken = extractTokenFromSourceURI(sourceURI)
	}
	if fetchToken == "" || sourceURI == "" {
		return feishuImportItemResult{
			SourceURI: sourceURI,
			Title:     title,
			Status:    "failed",
			Error:     "缺少有效的飞书文档标识（node_token / obj_token）",
		}
	}

	// Determine target docID (reuse existing ID when overwriting same source_uri in this KB).
	existing, err := s.store.FindDocumentBySourceURI(ctx, kbID, sourceURI)
	if err != nil {
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: "查询已导入记录失败"}
	}
	docID := uuid.NewString()
	if existing != nil {
		docID = existing.ID
	}

	kbDir := filepath.Join(s.cfg.FilesDir, kbID)
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: "创建本地存储目录失败"}
	}

	// Stage localized images under data/files/<kb_id>/<doc_id>/assets_tmp_<rand> before atomic swap.
	docAssetParent := filepath.Join(kbDir, docID)
	finalAssetsDir := filepath.Join(docAssetParent, "assets")
	stagedAssetsDir := filepath.Join(docAssetParent, fmt.Sprintf("assets_tmp_%s", uuid.NewString()[:8]))
	assetURLPrefix := fmt.Sprintf("/api/kbs/%s/docs/%s/assets", kbID, docID)

	fetched, err := s.connectors.Feishu().FetchDoc(ctx, fetchToken, stagedAssetsDir, assetURLPrefix)
	if err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: err.Error()}
	}

	if title == "" {
		title = strings.TrimSpace(fetched.Title)
	}
	if title == "" {
		title = extractHeadingTitle(fetched.Markdown, fetchToken)
	}

	parsed, err := parser.BuildParsedMarkdownDocument(title, fetched.Markdown)
	if err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: err.Error()}
	}

	if objToken == "" {
		objToken = fetched.DocumentID
	}
	webURL := strings.TrimSpace(item.WebURL)
	if webURL == "" {
		if strings.HasPrefix(sourceURI, "feishu://wiki/") && nodeToken != "" {
			webURL = "https://feishu.cn/wiki/" + nodeToken
		} else if objToken != "" {
			webURL = "https://feishu.cn/docx/" + objToken
		}
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	meta := connector.FeishuSourceMeta{
		SpaceID:    strings.TrimSpace(item.SpaceID),
		SpaceName:  strings.TrimSpace(item.SpaceName),
		NodeToken:  nodeToken,
		ObjToken:   objToken,
		ObjType:    strings.ToUpper(strings.TrimSpace(item.ObjType)),
		WebURL:     webURL,
		RevisionID: fetched.RevisionID,
		SyncedAt:   nowISO,
	}
	if meta.ObjType == "" {
		meta.ObjType = "DOCX"
	}
	metaBytes, _ := json.Marshal(meta)

	storedPath := filepath.Join(kbDir, docID+".md")
	rawBytes := []byte(parsed.ContentMD)
	if err := os.WriteFile(storedPath, rawBytes, 0o644); err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: "保存本地 Markdown 快照失败"}
	}

	// Scope hash by source_uri so distinct Feishu docs with identical stub text never collide.
	sum := sha256.Sum256([]byte("feishu:" + sourceURI + "\n" + parsed.ContentMD))
	contentHash := hex.EncodeToString(sum[:])

	doc := &db.Document{
		ID:             docID,
		KBID:           kbID,
		Title:          title,
		FileType:       "md",
		FileSize:       int64(len(rawBytes)),
		FilePath:       storedPath,
		ContentHash:    contentHash,
		ContentMD:      parsed.ContentMD,
		Outline:        parsed.Outline,
		CharCount:      parsed.CharCount,
		ParseStatus:    db.ParseStatusReady,
		ParseEngine:    "feishu",
		SourceType:     db.SourceTypeFeishu,
		SourceURI:      sourceURI,
		SourceMetaJSON: string(metaBytes),
	}

	backupAssetsDir, hadOldAssets, swapErr := swapFeishuAssetsDir(docAssetParent, finalAssetsDir, stagedAssetsDir, len(fetched.DownloadedFiles) > 0)
	if swapErr != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: "保存文档图片资源失败"}
	}

	updated, err := s.store.UpsertDocumentBySourceURI(ctx, doc, parsed.Sections)
	if err != nil {
		rollbackFeishuAssetsDir(finalAssetsDir, backupAssetsDir, hadOldAssets)
		if existing == nil {
			_ = os.Remove(storedPath)
		}
		s.logger.Error("upsert feishu doc failed", "source_uri", sourceURI, "err", err)
		return feishuImportItemResult{SourceURI: sourceURI, Title: title, Status: "failed", Error: "写入本地知识库索引失败"}
	}
	if hadOldAssets {
		_ = os.RemoveAll(backupAssetsDir)
	}

	doc.ContentMD = ""
	status := "imported"
	if updated {
		status = "updated"
	}
	return feishuImportItemResult{
		SourceURI:  sourceURI,
		Title:      doc.Title,
		Status:     status,
		RevisionID: fetched.RevisionID,
		AssetCount: len(fetched.DownloadedFiles),
		Document:   doc,
	}
}

func (s *Server) handleSyncFeishuDoc(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	kbID := r.PathValue("kb_id")
	docID := r.PathValue("doc_id")

	existing, err := s.store.GetDocument(r.Context(), kbID, docID, false)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	if err != nil {
		s.logger.Error("load doc for feishu sync failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "查询文档失败")
		return
	}
	if existing.SourceType != db.SourceTypeFeishu {
		writeError(w, http.StatusBadRequest, "仅支持对飞书导入文档执行同步")
		return
	}

	meta := connector.ParseFeishuSourceMeta(existing.SourceMetaJSON)
	fetchToken := firstNonEmptyStr(meta.NodeToken, meta.ObjToken, extractTokenFromSourceURI(existing.SourceURI))
	if fetchToken == "" {
		writeError(w, http.StatusBadRequest, "缺少飞书文档标识，无法同步")
		return
	}

	kbDir := filepath.Join(s.cfg.FilesDir, kbID)
	docAssetParent := filepath.Join(kbDir, docID)
	finalAssetsDir := filepath.Join(docAssetParent, "assets")
	stagedAssetsDir := filepath.Join(docAssetParent, fmt.Sprintf("assets_tmp_%s", uuid.NewString()[:8]))
	assetURLPrefix := fmt.Sprintf("/api/kbs/%s/docs/%s/assets", kbID, docID)

	fetched, err := s.connectors.Feishu().FetchDoc(r.Context(), fetchToken, stagedAssetsDir, assetURLPrefix)
	if err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		s.writeConnectorError(w, "sync feishu doc", err)
		return
	}

	prevRevision := meta.RevisionID
	nowISO := time.Now().UTC().Format(time.RFC3339)

	// Incremental sync short-circuit: when revision_id matches, skip reparsing & FTS rewrite.
	if prevRevision > 0 && fetched.RevisionID > 0 && fetched.RevisionID == prevRevision {
		_ = os.RemoveAll(stagedAssetsDir)
		meta.SyncedAt = nowISO
		metaBytes, _ := json.Marshal(meta)
		_ = s.store.UpdateDocumentSourceMeta(r.Context(), kbID, docID, string(metaBytes))
		existing.SourceMetaJSON = string(metaBytes)

		writeData(w, http.StatusOK, map[string]any{
			"unchanged":            true,
			"revision_id":          fetched.RevisionID,
			"previous_revision_id": prevRevision,
			"synced_at":            nowISO,
			"document":             existing,
			"latency_ms":           time.Since(start).Milliseconds(),
		})
		return
	}

	title := strings.TrimSpace(fetched.Title)
	if title == "" {
		title = existing.Title
	}
	parsed, err := parser.BuildParsedMarkdownDocument(title, fetched.Markdown)
	if err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		writeError(w, http.StatusInternalServerError, "创建存储目录失败")
		return
	}
	storedPath := existing.FilePath
	if storedPath == "" {
		storedPath = filepath.Join(kbDir, docID+".md")
	}
	rawBytes := []byte(parsed.ContentMD)
	if err := os.WriteFile(storedPath, rawBytes, 0o644); err != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		writeError(w, http.StatusInternalServerError, "更新本地快照失败")
		return
	}

	if meta.ObjToken == "" && fetched.DocumentID != "" {
		meta.ObjToken = fetched.DocumentID
	}
	meta.RevisionID = fetched.RevisionID
	meta.SyncedAt = nowISO
	metaBytes, _ := json.Marshal(meta)

	sum := sha256.Sum256([]byte("feishu:" + existing.SourceURI + "\n" + parsed.ContentMD))
	existing.Title = title
	existing.FileType = "md"
	existing.FileSize = int64(len(rawBytes))
	existing.FilePath = storedPath
	existing.ContentHash = hex.EncodeToString(sum[:])
	existing.ContentMD = parsed.ContentMD
	existing.Outline = parsed.Outline
	existing.CharCount = parsed.CharCount
	existing.ParseEngine = "feishu"
	existing.SourceMetaJSON = string(metaBytes)

	backupAssetsDir, hadOldAssets, swapErr := swapFeishuAssetsDir(docAssetParent, finalAssetsDir, stagedAssetsDir, len(fetched.DownloadedFiles) > 0)
	if swapErr != nil {
		_ = os.RemoveAll(stagedAssetsDir)
		writeError(w, http.StatusInternalServerError, "更新文档插图失败")
		return
	}

	if err := s.store.UpdateImportedDocumentContent(r.Context(), existing, parsed.Sections); err != nil {
		rollbackFeishuAssetsDir(finalAssetsDir, backupAssetsDir, hadOldAssets)
		s.logger.Error("update synced feishu doc failed", "doc_id", docID, "err", err)
		writeError(w, http.StatusInternalServerError, "更新文档索引失败")
		return
	}
	if hadOldAssets {
		_ = os.RemoveAll(backupAssetsDir)
	}

	existing.ContentMD = ""
	writeData(w, http.StatusOK, map[string]any{
		"unchanged":            false,
		"revision_id":          fetched.RevisionID,
		"previous_revision_id": prevRevision,
		"synced_at":            nowISO,
		"asset_count":          len(fetched.DownloadedFiles),
		"document":             existing,
		"latency_ms":           time.Since(start).Milliseconds(),
	})
}

// ==================== Helpers ====================

func (s *Server) writeConnectorError(w http.ResponseWriter, op string, err error) {
	if errors.Is(err, connector.ErrCLINotInstalled) {
		writeError(w, http.StatusPreconditionFailed, err.Error())
		return
	}
	s.logger.Warn(op+" failed", "err", err)
	writeError(w, http.StatusBadGateway, err.Error())
}

func swapFeishuAssetsDir(parentDir, finalDir, stagedDir string, hasNewAssets bool) (backupDir string, hadOld bool, err error) {
	if _, stErr := os.Stat(finalDir); stErr == nil {
		backupDir = filepath.Join(parentDir, fmt.Sprintf("assets_old_%s", uuid.NewString()[:8]))
		if err := os.Rename(finalDir, backupDir); err == nil {
			hadOld = true
		}
	}
	if hasNewAssets {
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			rollbackFeishuAssetsDir(finalDir, backupDir, hadOld)
			return "", false, err
		}
		if err := os.Rename(stagedDir, finalDir); err != nil {
			rollbackFeishuAssetsDir(finalDir, backupDir, hadOld)
			return "", false, err
		}
	} else {
		_ = os.RemoveAll(stagedDir)
	}
	return backupDir, hadOld, nil
}

func rollbackFeishuAssetsDir(finalDir, backupDir string, hadOld bool) {
	_ = os.RemoveAll(finalDir)
	if hadOld && backupDir != "" {
		_ = os.Rename(backupDir, finalDir)
	}
}

func extractTokenFromSourceURI(uri string) string {
	uri = strings.TrimSpace(uri)
	for _, prefix := range []string{"feishu://wiki/", "feishu://docx/", "feishu://doc/"} {
		if strings.HasPrefix(uri, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(uri, prefix))
		}
	}
	return ""
}

func extractHeadingTitle(md, fallback string) string {
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			if t := strings.TrimSpace(strings.TrimPrefix(trimmed, "# ")); t != "" {
				return t
			}
		}
	}
	return fallback
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
