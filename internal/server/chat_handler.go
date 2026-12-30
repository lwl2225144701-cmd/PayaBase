package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"payabase/internal/agent"
	"payabase/internal/db"
)

type createConvRequest struct {
	Title   string `json:"title"`
	KBID    string `json:"kb_id"`
	ModelID string `json:"model_id"`
}

type updateConvRequest struct {
	Title   *string `json:"title"`
	KBID    *string `json:"kb_id"`
	ModelID *string `json:"model_id"`
}

type chatRequest struct {
	Message string   `json:"message"`
	KBID    string   `json:"kb_id"`
	DocIDs  []string `json:"doc_ids"`
	ModelID string   `json:"model_id"`
}

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	convs, err := s.store.ListConversations(r.Context(), 50)
	if err != nil {
		s.logger.Error("list conversations failed", "err", err)
		writeError(w, http.StatusInternalServerError, "获取会话列表失败")
		return
	}
	writeData(w, http.StatusOK, convs)
}

func (s *Server) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var req createConvRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "新对话"
	}
	kbID := strings.TrimSpace(req.KBID)
	if kbID != "" {
		if _, err := s.store.GetKB(r.Context(), kbID); isNotFound(err) {
			writeError(w, http.StatusNotFound, "指定的知识库不存在")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "查询知识库失败")
			return
		}
	}

	conv := &db.Conversation{
		ID:      uuid.NewString(),
		KBID:    kbID,
		ModelID: strings.TrimSpace(req.ModelID),
		Title:   title,
	}
	if err := s.store.CreateConversation(r.Context(), conv); err != nil {
		s.logger.Error("create conversation failed", "err", err)
		writeError(w, http.StatusInternalServerError, "创建会话失败")
		return
	}
	writeData(w, http.StatusCreated, conv)
}

func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("conv_id")
	conv, err := s.store.GetConversation(r.Context(), convID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "获取会话失败")
		return
	}

	msgs, err := s.store.ListMessages(r.Context(), conv.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "获取消息记录失败")
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"conversation": conv,
		"messages":     msgs,
	})
}

func (s *Server) handleUpdateConversation(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("conv_id")
	var req updateConvRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if req.KBID != nil && strings.TrimSpace(*req.KBID) != "" {
		if _, err := s.store.GetKB(r.Context(), strings.TrimSpace(*req.KBID)); isNotFound(err) {
			writeError(w, http.StatusNotFound, "指定的知识库不存在")
			return
		}
	}

	updated, err := s.store.UpdateConversation(r.Context(), convID, req.Title, req.KBID, req.ModelID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新会话失败")
		return
	}
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("conv_id")
	if err := s.store.DeleteConversation(r.Context(), convID); isNotFound(err) {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "删除会话失败")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"deleted": convID})
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("conv_id")
	conv, err := s.store.GetConversation(r.Context(), convID)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询会话失败")
		return
	}

	var req chatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	userMsg := strings.TrimSpace(req.Message)
	if userMsg == "" {
		writeError(w, http.StatusBadRequest, "消息内容不能为空")
		return
	}

	// Resolve effective KB & Model (request overrides conversation defaults).
	effectiveKB := conv.KBID
	if req.KBID != "" {
		if req.KBID == "none" {
			effectiveKB = ""
		} else {
			if _, err := s.store.GetKB(r.Context(), req.KBID); isNotFound(err) {
				writeError(w, http.StatusNotFound, "指定的知识库不存在")
				return
			}
			effectiveKB = req.KBID
		}
	}

	effectiveModelID := strings.TrimSpace(req.ModelID)
	if effectiveModelID == "" {
		effectiveModelID = conv.ModelID
	}
	modelCfg, err := s.resolveModelConfig(r.Context(), effectiveModelID)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFound(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	modelCfg.SessionID = conv.ID
	modelLabel := modelCfg.ModelName
	if effectiveModelID != "" {
		if m, err := s.store.GetModel(r.Context(), effectiveModelID); err == nil {
			modelLabel = m.Label
		}
	} else if m, err := s.store.GetDefaultModel(r.Context()); err == nil {
		modelLabel = m.Label
	}

	// Load recent conversation history BEFORE saving the new user turn.
	history, err := s.store.GetRecentMessages(r.Context(), conv.ID, 12)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取历史消息失败")
		return
	}

	// Persist user message & auto-title conversation on first turn.
	if err := s.store.AddMessage(r.Context(), &db.Message{
		ID:             uuid.NewString(),
		ConversationID: conv.ID,
		Role:           "user",
		Content:        userMsg,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "保存用户消息失败")
		return
	}

	if conv.Title == "" || conv.Title == "新对话" {
		autoTitle := autoTitleFromMessage(userMsg)
		_, _ = s.store.UpdateConversation(r.Context(), conv.ID, &autoTitle, nil, nil)
	}

	// Switch response to Server-Sent Events.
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

	var partialBuf strings.Builder
	emit := func(ev agent.Event) error {
		switch ev.Type {
		case "delta":
			if m, ok := ev.Data.(map[string]string); ok {
				partialBuf.WriteString(m["content"])
			}
		case "answer_reset":
			partialBuf.Reset()
		}
		return writeSSE(ev.Type, ev.Data)
	}

	result, runErr := s.agent.Run(r.Context(), agent.RunRequest{
		KBID:           effectiveKB,
		DocIDs:         req.DocIDs,
		ModelCfg:       modelCfg,
		History:        history,
		UserQuery:      userMsg,
		ConversationID: conv.ID,
		ModelLabel:     modelLabel,
	}, emit)

	if runErr != nil {
		if errors.Is(runErr, context.Canceled) {
			// User stopped generation: persist non-empty partial answer so history stays intact.
			if partial := strings.TrimSpace(partialBuf.String()); partial != "" {
				saveCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = s.store.AddMessage(saveCtx, &db.Message{
					ID:             uuid.NewString(),
					ConversationID: conv.ID,
					Role:           "assistant",
					Content:        partial,
				})
			}
			return
		}
		s.logger.Warn("agent run failed", "conv_id", conv.ID, "err", runErr)
		_ = writeSSE("error", map[string]string{"message": runErr.Error()})
		return
	}

	msgID := uuid.NewString()
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	saveErr := s.store.AddMessage(saveCtx, &db.Message{
		ID:             msgID,
		ConversationID: conv.ID,
		Role:           "assistant",
		Content:        result.Answer,
		ToolTrace:      result.ToolTrace,
		Citations:      result.Citations,
		ScopeMeta:      result.ScopeMeta,
		LatencyMS:      result.LatencyMS,
	})
	if saveErr != nil {
		s.logger.Error("save assistant message failed", "conv_id", conv.ID, "err", saveErr)
	} else if result.TraceID != "" {
		if err := s.traces.UpdateMessageID(saveCtx, result.TraceID, msgID); err != nil {
			s.logger.Warn("link trace to message failed", "trace_id", result.TraceID, "err", err)
		} else if result.Trace != nil {
			result.Trace.MessageID = msgID
		}
	}

	done := map[string]any{
		"message_id": msgID,
		"latency_ms": result.LatencyMS,
		"fast_path":  result.FastPath,
		"scope_meta": result.ScopeMeta,
	}
	if result.Trace != nil {
		done["trace_id"] = result.TraceID
		done["trace"] = result.Trace
	}
	_ = writeSSE("done", done)
}

func autoTitleFromMessage(msg string) string {
	clean := strings.Join(strings.Fields(msg), " ")
	runes := []rune(clean)
	if len(runes) > 24 {
		return string(runes[:24]) + "..."
	}
	if len(runes) == 0 {
		return "新对话"
	}
	return clean
}
