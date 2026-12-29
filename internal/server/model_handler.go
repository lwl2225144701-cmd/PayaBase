package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"payabase/internal/db"
	"payabase/internal/llm"
)

const ollamaIDPrefix = "ollama:"

// ModelView is the safe public representation of both saved and auto-discovered models.
type ModelView struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	ModelName  string `json:"model_name"`
	Source     string `json:"source"` // saved | ollama
	HasAPIKey  bool   `json:"has_api_key"`
	IsDefault  bool   `json:"is_default"`
	TimeoutSec int    `json:"timeout_sec"`
}

type createModelRequest struct {
	Label      string `json:"label"`
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	APIKey     string `json:"api_key"`
	ModelName  string `json:"model_name"`
	IsDefault  bool   `json:"is_default"`
	TimeoutSec int    `json:"timeout_sec"`
}

type updateModelRequest struct {
	Label      string  `json:"label"`
	Provider   string  `json:"provider"`
	BaseURL    string  `json:"base_url"`
	APIKey     *string `json:"api_key"` // nil = keep existing; non-nil = overwrite
	ModelName  string  `json:"model_name"`
	IsDefault  bool    `json:"is_default"`
	TimeoutSec int     `json:"timeout_sec"`
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	saved, err := s.store.ListModels(r.Context())
	if err != nil {
		s.logger.Error("list models failed", "err", err)
		writeError(w, http.StatusInternalServerError, "获取模型列表失败")
		return
	}

	out := make([]ModelView, 0, len(saved)+4)
	savedOllamaNames := make(map[string]struct{})
	for _, m := range saved {
		if m.Provider == llm.ProviderOllama {
			savedOllamaNames[m.ModelName] = struct{}{}
		}
		out = append(out, ModelView{
			ID:         m.ID,
			Label:      m.Label,
			Provider:   m.Provider,
			BaseURL:    m.BaseURL,
			ModelName:  m.ModelName,
			Source:     "saved",
			HasAPIKey:  m.HasAPIKey,
			IsDefault:  m.IsDefault,
			TimeoutSec: m.TimeoutSec,
		})
	}

	// Append locally discovered Ollama models not already saved.
	if s.ollama != nil {
		for _, om := range s.ollama.ListModels(r.Context()) {
			if om.Name == "" {
				continue
			}
			if _, dup := savedOllamaNames[om.Name]; dup {
				continue
			}
			out = append(out, ModelView{
				ID:         ollamaIDPrefix + om.Name,
				Label:      om.Name + " (本地 Ollama)",
				Provider:   llm.ProviderOllama,
				BaseURL:    s.cfg.OllamaBaseURL,
				ModelName:  om.Name,
				Source:     "ollama",
				HasAPIKey:  false,
				IsDefault:  false,
				TimeoutSec: 90,
			})
		}
	}

	writeData(w, http.StatusOK, out)
}

func (s *Server) handleCreateModel(w http.ResponseWriter, r *http.Request) {
	var req createModelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	model, err := s.validateAndBuildModel(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.store.CreateModel(r.Context(), model); err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "已存在同名的模型配置，请更换显示名称")
			return
		}
		s.logger.Error("create model failed", "err", err)
		writeError(w, http.StatusInternalServerError, "创建模型配置失败")
		return
	}

	writeData(w, http.StatusCreated, savedModelView(model))
}

func (s *Server) handleUpdateModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("model_id")
	var req updateModelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	provider, err := llm.NormalizeProvider(req.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" && provider == llm.ProviderOllama {
		baseURL = s.cfg.OllamaBaseURL
	}
	baseURL, err = llm.ValidateBaseURL(baseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	label := strings.TrimSpace(req.Label)
	modelName := strings.TrimSpace(req.ModelName)
	if label == "" || modelName == "" {
		writeError(w, http.StatusBadRequest, "模型显示名称和 model_name 不能为空")
		return
	}

	model := &db.LLMModel{
		ID:         id,
		Label:      label,
		Provider:   provider,
		BaseURL:    baseURL,
		ModelName:  modelName,
		IsDefault:  req.IsDefault,
		TimeoutSec: req.TimeoutSec,
	}

	updateKey := false
	if req.APIKey != nil {
		updateKey = true
		enc, err := llm.EncryptAPIKey(s.cfg.SecretKey, strings.TrimSpace(*req.APIKey))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "加密 API Key 失败")
			return
		}
		model.APIKeyEncrypted = enc
	}

	updated, err := s.store.UpdateModel(r.Context(), model, updateKey)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "模型配置不存在")
		return
	}
	if errors.Is(err, db.ErrConflict) {
		writeError(w, http.StatusConflict, "已存在同名的模型配置，请更换显示名称")
		return
	}
	if err != nil {
		s.logger.Error("update model failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "更新模型配置失败")
		return
	}

	writeData(w, http.StatusOK, savedModelView(updated))
}

func (s *Server) handleDeleteModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("model_id")
	if err := s.store.DeleteModel(r.Context(), id); isNotFound(err) {
		writeError(w, http.StatusNotFound, "模型配置不存在")
		return
	} else if err != nil {
		s.logger.Error("delete model failed", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "删除模型配置失败")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleSetDefaultModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("model_id")

	// Allow pinning an auto-discovered Ollama model as default by persisting a record for it.
	if strings.HasPrefix(id, ollamaIDPrefix) {
		modelName := strings.TrimPrefix(id, ollamaIDPrefix)
		if modelName == "" {
			writeError(w, http.StatusBadRequest, "无效的 Ollama 模型名")
			return
		}
		m := &db.LLMModel{
			ID:         uuid.NewString(),
			Label:      modelName + " (Ollama)",
			Provider:   llm.ProviderOllama,
			BaseURL:    s.cfg.OllamaBaseURL,
			ModelName:  modelName,
			IsDefault:  true,
			TimeoutSec: 90,
		}
		if err := s.store.CreateModel(r.Context(), m); err != nil {
			if errors.Is(err, db.ErrConflict) {
				// Find existing saved Ollama model and mark it default.
				all, _ := s.store.ListModels(r.Context())
				for _, item := range all {
					if item.Provider == llm.ProviderOllama && item.ModelName == modelName {
						if updated, err := s.store.SetDefaultModel(r.Context(), item.ID); err == nil {
							writeData(w, http.StatusOK, savedModelView(updated))
							return
						}
					}
				}
			}
			writeError(w, http.StatusInternalServerError, "设置默认模型失败")
			return
		}
		writeData(w, http.StatusOK, savedModelView(m))
		return
	}

	updated, err := s.store.SetDefaultModel(r.Context(), id)
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "模型配置不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "设置默认模型失败")
		return
	}
	writeData(w, http.StatusOK, savedModelView(updated))
}

func (s *Server) handleTestSavedModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("model_id")
	cfg, err := s.resolveModelConfig(r.Context(), id)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFound(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}

	cfg.SessionID = "probe_" + id
	start := time.Now()
	if err := s.llmClient.TestConnection(r.Context(), cfg); err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    err.Error(),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"ok":         true,
		"message":    "连接成功",
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

func (s *Server) handleTestInlineModel(w http.ResponseWriter, r *http.Request) {
	var req createModelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	provider, err := llm.NormalizeProvider(req.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" && provider == llm.ProviderOllama {
		baseURL = s.cfg.OllamaBaseURL
	}
	baseURL, err = llm.ValidateBaseURL(baseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	modelName := strings.TrimSpace(req.ModelName)
	if modelName == "" {
		writeError(w, http.StatusBadRequest, "model_name 不能为空")
		return
	}

	cfg := llm.ModelConfig{
		Provider:  provider,
		BaseURL:   baseURL,
		APIKey:    strings.TrimSpace(req.APIKey),
		ModelName: modelName,
		SessionID: "probe_" + uuid.NewString(),
		Timeout:   15 * time.Second,
	}
	start := time.Now()
	if err := s.llmClient.TestConnection(r.Context(), cfg); err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    err.Error(),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"ok":         true,
		"message":    "连接成功",
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

func (s *Server) validateAndBuildModel(req createModelRequest) (*db.LLMModel, error) {
	provider, err := llm.NormalizeProvider(req.Provider)
	if err != nil {
		return nil, err
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" && provider == llm.ProviderOllama {
		baseURL = s.cfg.OllamaBaseURL
	}
	baseURL, err = llm.ValidateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(req.Label)
	modelName := strings.TrimSpace(req.ModelName)
	if label == "" {
		return nil, errors.New("显示名称 label 不能为空")
	}
	if modelName == "" {
		return nil, errors.New("模型名称 model_name 不能为空")
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if provider == llm.ProviderOpenAICompatible && apiKey == "" {
		return nil, errors.New("OpenAI 兼容模型需要填写 api_key")
	}

	enc, err := llm.EncryptAPIKey(s.cfg.SecretKey, apiKey)
	if err != nil {
		return nil, fmt.Errorf("加密 api_key 失败: %w", err)
	}

	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 90
	}

	return &db.LLMModel{
		ID:              uuid.NewString(),
		Label:           label,
		Provider:        provider,
		BaseURL:         baseURL,
		APIKeyEncrypted: enc,
		ModelName:       modelName,
		IsDefault:       req.IsDefault,
		TimeoutSec:      timeout,
	}, nil
}

// resolveModelConfig resolves a model_id (saved UUID, "ollama:<name>", or empty -> default/fallback).
func (s *Server) resolveModelConfig(ctx context.Context, modelID string) (llm.ModelConfig, error) {
	modelID = strings.TrimSpace(modelID)

	if strings.HasPrefix(modelID, ollamaIDPrefix) {
		name := strings.TrimSpace(strings.TrimPrefix(modelID, ollamaIDPrefix))
		if name == "" {
			return llm.ModelConfig{}, errors.New("无效的 Ollama 模型标识")
		}
		return llm.ModelConfig{
			Provider:  llm.ProviderOllama,
			BaseURL:   s.cfg.OllamaBaseURL,
			ModelName: name,
			Timeout:   90 * time.Second,
		}, nil
	}

	var row *db.LLMModel
	var err error
	if modelID != "" {
		row, err = s.store.GetModel(ctx, modelID)
		if err != nil {
			return llm.ModelConfig{}, err
		}
	} else {
		row, err = s.store.GetDefaultModel(ctx)
		if errors.Is(err, db.ErrNotFound) {
			// Fallback to first locally available Ollama model if no saved model exists.
			if s.ollama != nil {
				if local := s.ollama.ListModels(ctx); len(local) > 0 {
					return llm.ModelConfig{
						Provider:  llm.ProviderOllama,
						BaseURL:   s.cfg.OllamaBaseURL,
						ModelName: local[0].Name,
						Timeout:   90 * time.Second,
					}, nil
				}
			}
			return llm.ModelConfig{}, errors.New("尚未配置可用模型，请先在「模型设置」页添加模型或启动本地 Ollama")
		}
		if err != nil {
			return llm.ModelConfig{}, err
		}
	}

	apiKey, err := llm.DecryptAPIKey(s.cfg.SecretKey, row.APIKeyEncrypted)
	if err != nil {
		return llm.ModelConfig{}, fmt.Errorf("模型 %s 的 API Key 解密失败，请重新保存", row.Label)
	}
	timeout := time.Duration(row.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	return llm.ModelConfig{
		Provider:  row.Provider,
		BaseURL:   row.BaseURL,
		APIKey:    apiKey,
		ModelName: row.ModelName,
		Timeout:   timeout,
	}, nil
}

func savedModelView(m *db.LLMModel) ModelView {
	return ModelView{
		ID:         m.ID,
		Label:      m.Label,
		Provider:   m.Provider,
		BaseURL:    m.BaseURL,
		ModelName:  m.ModelName,
		Source:     "saved",
		HasAPIKey:  m.HasAPIKey,
		IsDefault:  m.IsDefault,
		TimeoutSec: m.TimeoutSec,
	}
}
