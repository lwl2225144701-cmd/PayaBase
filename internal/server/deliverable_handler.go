package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"payabase/internal/agent"
	"payabase/internal/db"
)

type generateDeliverableRequest struct {
	DocIDs      []string `json:"doc_ids"`
	ModelID     string   `json:"model_id"`
	Instruction string   `json:"instruction"`
}

func (s *Server) handleListDeliverables(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	allDocs, err := s.store.ListDocuments(r.Context(), kbID, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取文档列表失败")
		return
	}

	var requestedDocIDs []string
	if raw := strings.TrimSpace(r.URL.Query().Get("doc_ids")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if id := strings.TrimSpace(part); id != "" {
				requestedDocIDs = append(requestedDocIDs, id)
			}
		}
	}

	activeScopeDocs := db.FilterDocsByIDs(allDocs, requestedDocIDs)
	currentSig := db.ComputeSourceSignature(activeScopeDocs)

	list, err := s.store.ListDeliverables(r.Context(), kbID)
	if err != nil {
		s.logger.Error("list deliverables failed", "kb_id", kbID, "err", err)
		writeError(w, http.StatusInternalServerError, "读取成品快照失败")
		return
	}

	for i := range list {
		list[i].IsStale = currentSig != "" && list[i].SourceSignature != currentSig
	}

	writeData(w, http.StatusOK, map[string]any{
		"deliverables":      list,
		"current_signature": currentSig,
		"total_docs":        len(allDocs),
		"in_scope_docs":     len(activeScopeDocs),
	})
}

func (s *Server) handleGenerateDeliverable(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	kindStr := r.PathValue("kind")
	if !db.IsValidDeliverableKind(kindStr) {
		writeError(w, http.StatusBadRequest, "不支持的成品类型")
		return
	}
	if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "知识库不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "查询知识库失败")
		return
	}

	var req generateDeliverableRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
	}

	modelCfg, err := s.resolveModelConfig(r.Context(), req.ModelID)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFound(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	modelCfg.SessionID = "deliv_" + kbID + "_" + kindStr

	modelLabel := modelCfg.ModelName
	if req.ModelID != "" && !strings.HasPrefix(req.ModelID, ollamaIDPrefix) {
		if m, err := s.store.GetModel(r.Context(), req.ModelID); err == nil {
			modelLabel = m.Label
		}
	} else if req.ModelID == "" {
		if m, err := s.store.GetDefaultModel(r.Context()); err == nil {
			modelLabel = m.Label
		}
	}

	genReq := agent.DeliverableRequest{
		KBID:        kbID,
		Kind:        db.DeliverableKind(kindStr),
		DocIDs:      req.DocIDs,
		Instruction: req.Instruction,
		ModelCfg:    modelCfg,
		ModelLabel:  modelLabel,
	}

	wantsSSE := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream")
	if !wantsSSE {
		deliverable, genErr := s.agent.GenerateDeliverable(r.Context(), genReq, nil)
		if genErr != nil {
			s.logger.Warn("generate deliverable failed", "kb_id", kbID, "kind", kindStr, "err", genErr)
			writeError(w, http.StatusBadRequest, genErr.Error())
			return
		}
		writeData(w, http.StatusOK, deliverable)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "当前响应不支持流式推送")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	writeSSE := func(eventType string, data any) error {
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, raw); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	deliverable, genErr := s.agent.GenerateDeliverable(r.Context(), genReq, func(ev agent.Event) error {
		return writeSSE(ev.Type, ev.Data)
	})
	if genErr != nil {
		s.logger.Warn("generate deliverable sse failed", "kb_id", kbID, "kind", kindStr, "err", genErr)
		_ = writeSSE("error", map[string]string{"message": genErr.Error()})
		return
	}
	_ = writeSSE("deliverable", deliverable)
}

func (s *Server) handleDeleteDeliverable(w http.ResponseWriter, r *http.Request) {
	kbID := r.PathValue("kb_id")
	kindStr := r.PathValue("kind")
	if !db.IsValidDeliverableKind(kindStr) {
		writeError(w, http.StatusBadRequest, "不支持的成品类型")
		return
	}
	if err := s.store.DeleteDeliverable(r.Context(), kbID, db.DeliverableKind(kindStr)); isNotFound(err) {
		writeError(w, http.StatusNotFound, "成品快照不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "删除成品快照失败")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"deleted": kindStr})
}
