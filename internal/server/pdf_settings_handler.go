package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"payabase/internal/llm"
	"payabase/internal/parser"
)

const pdfParserSettingKey = "pdf_parser_config"

type storedPDFParserConfig struct {
	Mode            string `json:"mode"`
	FallbackEngine  string `json:"fallback_engine"`
	Endpoint        string `json:"endpoint"`
	APIKeyEncrypted string `json:"api_key_encrypted,omitempty"` // base64 of AES-GCM ciphertext
	ModelName       string `json:"model_name"`
	MaxPages        int    `json:"max_pages"`
	TimeoutSec      int    `json:"timeout_sec"`
}

// PDFParserConfigView is the safe public representation returned to the frontend.
type PDFParserConfigView struct {
	Mode                string `json:"mode"`
	FallbackEngine      string `json:"fallback_engine"`
	Endpoint            string `json:"endpoint"`
	ModelName           string `json:"model_name"`
	MaxPages            int    `json:"max_pages"`
	TimeoutSec          int    `json:"timeout_sec"`
	HasAPIKey           bool   `json:"has_api_key"`
	PDFRenderer         string `json:"pdf_renderer"` // pdftoppm | mutool | macos_pdfkit | none
	AutoFallbackReady   bool   `json:"auto_fallback_ready"`
	AutoFallbackSummary string `json:"auto_fallback_summary"`
}

type updatePDFParserRequest struct {
	Mode           string  `json:"mode"`
	FallbackEngine string  `json:"fallback_engine"`
	Endpoint       string  `json:"endpoint"`
	APIKey         *string `json:"api_key"` // nil = keep existing; "" = clear; non-empty = update
	ModelName      string  `json:"model_name"`
	MaxPages       int     `json:"max_pages"`
	TimeoutSec     int     `json:"timeout_sec"`
}

// isLikelyVisionModel heuristically detects multimodal / vision-capable model IDs
// so adaptive PDF parsing never sends page images to text-only models (e.g. deepseek-chat).
func isLikelyVisionModel(modelName string) bool {
	m := strings.ToLower(strings.TrimSpace(modelName))
	if m == "" {
		return false
	}
	// Explicit text-only exclusions.
	if strings.Contains(m, "embedding") || strings.Contains(m, "rerank") || strings.Contains(m, "whisper") {
		return false
	}
	visionHints := []string{
		"gpt-4o", "gpt-4.1", "gpt-5", "chatgpt-4o", "o4-mini",
		"gemini-1.5", "gemini-2", "gemini-3",
		"claude-3", "claude-4", "claude-sonnet", "claude-opus", "claude-haiku",
		"deepseek-v4", "deepseek-v5", "deepseek-vl",
		"qwen-vl", "qwen2-vl", "qwen2.5-vl", "qwen2.5vl", "qwen3-vl", "qwen3vl", "qwen2.5-omni", "qwen3-omni", "qwen-omni", "qvq",
		"glm-4v", "glm-4.1v", "glm-4.5v", "glm-4.6v", "glm-5",
		"doubao-vision", "doubao-1.5-vision", "doubao-seed",
		"kimi-vl", "kimi-k2.5", "internvl", "minicpm-v", "llava", "pixtral",
		"llama3.2-vision", "llama-3.2-vision", "gemma3", "gemma-3",
		"yi-vision", "step-1v", "vision", "multimodal", "-vl", "_vl",
	}
	for _, hint := range visionHints {
		if strings.Contains(m, hint) {
			return true
		}
	}
	return false
}

func normalizeOllamaOpenAIBase(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		return "http://127.0.0.1:11434/v1"
	}
	if strings.HasSuffix(b, "/v1") {
		return b
	}
	return b + "/v1"
}

func (s *Server) loadStoredPDFParserConfig(ctx context.Context) storedPDFParserConfig {
	raw, ok, err := s.store.GetSetting(ctx, pdfParserSettingKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		def := (parser.PDFParserConfig{}).Normalize()
		return storedPDFParserConfig{
			Mode:           def.Mode,
			FallbackEngine: def.FallbackEngine,
			MaxPages:       def.MaxPages,
			TimeoutSec:     def.TimeoutSec,
		}
	}
	var st storedPDFParserConfig
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		def := (parser.PDFParserConfig{}).Normalize()
		return storedPDFParserConfig{
			Mode:           def.Mode,
			FallbackEngine: def.FallbackEngine,
			MaxPages:       def.MaxPages,
			TimeoutSec:     def.TimeoutSec,
		}
	}
	norm := parser.PDFParserConfig{
		Mode:           st.Mode,
		FallbackEngine: st.FallbackEngine,
		Endpoint:       st.Endpoint,
		ModelName:      st.ModelName,
		MaxPages:       st.MaxPages,
		TimeoutSec:     st.TimeoutSec,
	}.Normalize()
	st.Mode = norm.Mode
	st.FallbackEngine = norm.FallbackEngine
	st.Endpoint = norm.Endpoint
	st.ModelName = norm.ModelName
	st.MaxPages = norm.MaxPages
	st.TimeoutSec = norm.TimeoutSec
	return st
}

func (s *Server) loadPDFParserConfig(ctx context.Context) parser.PDFParserConfig {
	st := s.loadStoredPDFParserConfig(ctx)
	apiKey := ""
	if st.APIKeyEncrypted != "" {
		if cipherBytes, err := base64.StdEncoding.DecodeString(st.APIKeyEncrypted); err == nil {
			if plain, decErr := llm.DecryptAPIKey(s.cfg.SecretKey, cipherBytes); decErr == nil {
				apiKey = plain
			}
		}
	}
	return parser.PDFParserConfig{
		Mode:           st.Mode,
		FallbackEngine: st.FallbackEngine,
		Endpoint:       st.Endpoint,
		APIKey:         apiKey,
		ModelName:      st.ModelName,
		MaxPages:       st.MaxPages,
		TimeoutSec:     st.TimeoutSec,
	}.Normalize()
}

// discoverVisionFallback resolves the active default model (or local Ollama model) so
// scanned/corrupted PDFs automatically use silent vision fallback with zero extra config.
func (s *Server) discoverVisionFallback(ctx context.Context) (endpoint, modelName, apiKey, summary string, ok bool) {
	if parser.DetectPDFRenderer() == "none" {
		return "", "", "", "", false
	}

	// 1. Saved models: prefer the configured default model (or a known vision-capable saved model).
	if saved, err := s.store.ListModels(ctx); err == nil && len(saved) > 0 {
		pickModel := func(mID string) (string, string, string, string, bool) {
			full, err := s.store.GetModel(ctx, mID)
			if err != nil {
				return "", "", "", "", false
			}
			lower := strings.ToLower(strings.TrimSpace(full.ModelName))
			if strings.Contains(lower, "embedding") || strings.Contains(lower, "rerank") || strings.Contains(lower, "whisper") {
				return "", "", "", "", false
			}
			ep := strings.TrimRight(strings.TrimSpace(full.BaseURL), "/")
			if full.Provider == llm.ProviderOllama {
				ep = normalizeOllamaOpenAIBase(ep)
			}
			if ep == "" {
				return "", "", "", "", false
			}
			key := ""
			if len(full.APIKeyEncrypted) > 0 {
				if plain, decErr := llm.DecryptAPIKey(s.cfg.SecretKey, full.APIKeyEncrypted); decErr == nil {
					key = plain
				}
			}
			return ep, full.ModelName, key, fmt.Sprintf("已自动关联默认模型：%s（%s）", full.Label, full.ModelName), true
		}

		// Priority A: default model if it is vision-capable.
		for _, m := range saved {
			if m.IsDefault && isLikelyVisionModel(m.ModelName) {
				if ep, name, key, sum, ok := pickModel(m.ID); ok {
					return ep, name, key, sum, true
				}
			}
		}
		// Priority B: any other saved model explicitly known to be vision-capable.
		for _, m := range saved {
			if !m.IsDefault && isLikelyVisionModel(m.ModelName) {
				if ep, name, key, sum, ok := pickModel(m.ID); ok {
					return ep, name, key, sum, true
				}
			}
		}
		// Priority C: configured default model (or first saved model), allowing custom multimodal
		// model aliases without hardcoded allowlists; unsupported models surface a clear Chinese hint.
		for _, m := range saved {
			if m.IsDefault {
				if ep, name, key, sum, ok := pickModel(m.ID); ok {
					return ep, name, key, sum, true
				}
			}
		}
		for _, m := range saved {
			if ep, name, key, sum, ok := pickModel(m.ID); ok {
				return ep, name, key, sum, true
			}
		}
	}

	// 2. Check locally running Ollama models with a short probe timeout (vision models first).
	if s.ollama != nil {
		probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		local := s.ollama.ListModels(probeCtx)
		for _, om := range local {
			if isLikelyVisionModel(om.Name) {
				return normalizeOllamaOpenAIBase(s.cfg.OllamaBaseURL), om.Name, "", fmt.Sprintf("已自动发现本机 Ollama 视觉模型：%s", om.Name), true
			}
		}
		if len(local) > 0 && local[0].Name != "" {
			return normalizeOllamaOpenAIBase(s.cfg.OllamaBaseURL), local[0].Name, "", fmt.Sprintf("已自动关联本机 Ollama 模型：%s", local[0].Name), true
		}
	}

	return "", "", "", "", false
}

// resolveEffectivePDFParserConfig returns the runtime PDFParserConfig plus a human-readable
// status summary describing what adaptive enhancement fallback is currently ready.
func (s *Server) resolveEffectivePDFParserConfig(ctx context.Context) (parser.PDFParserConfig, string, bool) {
	cfg := s.loadPDFParserConfig(ctx)
	return s.resolveEffectiveFromConfig(ctx, cfg)
}

func (s *Server) resolveEffectiveFromConfig(ctx context.Context, cfg parser.PDFParserConfig) (parser.PDFParserConfig, string, bool) {
	cfg = cfg.Normalize()

	switch cfg.Mode {
	case parser.PDFModeBuiltin:
		return cfg, "已设为仅内置纯 Go（不调用任何外部服务）", false
	case parser.PDFModeMinerU:
		if cfg.Endpoint != "" {
			return cfg, fmt.Sprintf("强制所有 PDF 走 MinerU / Docling（%s）", cfg.Endpoint), true
		}
		return cfg, "未填写 MinerU / Docling 服务地址", false
	case parser.PDFModeVLM:
		if cfg.Endpoint != "" && cfg.ModelName != "" {
			return cfg, fmt.Sprintf("强制所有 PDF 走视觉模型（%s）", cfg.ModelName), true
		}
		return cfg, "未填写 VLM 接口地址或模型名称", false
	}

	// Adaptive Mode (PDFModeAuto)
	switch cfg.FallbackEngine {
	case parser.PDFFallbackNone:
		return cfg, "自适应仅内置（普通电子版极速解析；已关闭外部兜底）", false
	case parser.PDFFallbackMinerU:
		if cfg.Endpoint != "" {
			return cfg, fmt.Sprintf("扫描/乱码自动切换 MinerU · Docling（%s）", cfg.Endpoint), true
		}
		return cfg, "已选 MinerU 兜底，请填写服务地址", false
	case parser.PDFFallbackVLM:
		if cfg.Endpoint != "" && cfg.ModelName != "" {
			resolved := cfg
			if resolved.VisionBaseURL == "" {
				resolved.VisionBaseURL = cfg.Endpoint
				resolved.VisionModel = cfg.ModelName
				resolved.VisionAPIKey = cfg.APIKey
			}
			return resolved, fmt.Sprintf("扫描/乱码自动切换视觉模型（%s）", cfg.ModelName), true
		}
		return cfg, "已选 VLM 兜底，请填写接口地址与模型名", false
	default: // PDFFallbackAuto
		// Auto-discover vision-capable saved model or local Ollama VL model.
		if ep, model, key, summary, ok := s.discoverVisionFallback(ctx); ok {
			resolved := cfg
			resolved.FallbackEngine = parser.PDFFallbackVLM
			resolved.Endpoint = ep
			resolved.ModelName = model
			resolved.APIKey = key
			resolved.VisionBaseURL = ep
			resolved.VisionModel = model
			resolved.VisionAPIKey = key
			return resolved, summary + "（仅扫描/乱码自动触发）", true
		}
		return cfg, "普通电子版纯 Go 极速解析；当前未发现视觉模型（添加支持视觉的模型或绑定 MinerU 后自动解锁扫描件识别）", false
	}
}

func (s *Server) buildPDFParserView(ctx context.Context, st storedPDFParserConfig) PDFParserConfigView {
	apiKey := ""
	if st.APIKeyEncrypted != "" {
		if cipherBytes, err := base64.StdEncoding.DecodeString(st.APIKeyEncrypted); err == nil {
			if plain, decErr := llm.DecryptAPIKey(s.cfg.SecretKey, cipherBytes); decErr == nil {
				apiKey = plain
			}
		}
	}
	_, summary, ready := s.resolveEffectiveFromConfig(ctx, parser.PDFParserConfig{
		Mode:           st.Mode,
		FallbackEngine: st.FallbackEngine,
		Endpoint:       st.Endpoint,
		APIKey:         apiKey,
		ModelName:      st.ModelName,
		MaxPages:       st.MaxPages,
		TimeoutSec:     st.TimeoutSec,
	})
	return PDFParserConfigView{
		Mode:                st.Mode,
		FallbackEngine:      st.FallbackEngine,
		Endpoint:            st.Endpoint,
		ModelName:           st.ModelName,
		MaxPages:            st.MaxPages,
		TimeoutSec:          st.TimeoutSec,
		HasAPIKey:           st.APIKeyEncrypted != "",
		PDFRenderer:         parser.DetectPDFRenderer(),
		AutoFallbackReady:   ready,
		AutoFallbackSummary: summary,
	}
}

func (s *Server) handleGetPDFParserSettings(w http.ResponseWriter, r *http.Request) {
	st := s.loadStoredPDFParserConfig(r.Context())
	writeData(w, http.StatusOK, s.buildPDFParserView(r.Context(), st))
}

func (s *Server) handleUpdatePDFParserSettings(w http.ResponseWriter, r *http.Request) {
	var req updatePDFParserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	prev := s.loadStoredPDFParserConfig(r.Context())
	norm := parser.PDFParserConfig{
		Mode:           req.Mode,
		FallbackEngine: req.FallbackEngine,
		Endpoint:       req.Endpoint,
		ModelName:      req.ModelName,
		MaxPages:       req.MaxPages,
		TimeoutSec:     req.TimeoutSec,
	}.Normalize()

	needMinerU := norm.Mode == parser.PDFModeMinerU || (norm.Mode == parser.PDFModeAuto && norm.FallbackEngine == parser.PDFFallbackMinerU)
	needVLM := norm.Mode == parser.PDFModeVLM || (norm.Mode == parser.PDFModeAuto && norm.FallbackEngine == parser.PDFFallbackVLM)

	if needMinerU && norm.Endpoint == "" {
		writeError(w, http.StatusBadRequest, "MinerU / Docling 需要填写服务地址")
		return
	}
	if needVLM && (norm.Endpoint == "" || norm.ModelName == "") {
		writeError(w, http.StatusBadRequest, "视觉模型（VLM）需要填写接口地址与模型名称")
		return
	}

	next := storedPDFParserConfig{
		Mode:            norm.Mode,
		FallbackEngine:  norm.FallbackEngine,
		Endpoint:        norm.Endpoint,
		APIKeyEncrypted: prev.APIKeyEncrypted,
		ModelName:       norm.ModelName,
		MaxPages:        norm.MaxPages,
		TimeoutSec:      norm.TimeoutSec,
	}

	if req.APIKey != nil {
		trimmed := strings.TrimSpace(*req.APIKey)
		if trimmed == "" {
			next.APIKeyEncrypted = ""
		} else {
			enc, err := llm.EncryptAPIKey(s.cfg.SecretKey, trimmed)
			if err != nil {
				s.logger.Error("encrypt pdf parser key failed", "err", err)
				writeError(w, http.StatusInternalServerError, "加密保存 API Key 失败")
				return
			}
			next.APIKeyEncrypted = base64.StdEncoding.EncodeToString(enc)
		}
	}

	encoded, err := json.Marshal(next)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "序列化配置失败")
		return
	}
	if err := s.store.SetSetting(r.Context(), pdfParserSettingKey, string(encoded)); err != nil {
		s.logger.Error("save pdf parser config failed", "err", err)
		writeError(w, http.StatusInternalServerError, "保存 PDF 解析配置失败")
		return
	}

	writeData(w, http.StatusOK, s.buildPDFParserView(r.Context(), next))
}

func (s *Server) handleTestPDFParserSettings(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var req updatePDFParserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	apiKey := ""
	if req.APIKey != nil {
		apiKey = strings.TrimSpace(*req.APIKey)
	} else {
		apiKey = s.loadPDFParserConfig(r.Context()).APIKey
	}

	candidate := parser.PDFParserConfig{
		Mode:           req.Mode,
		FallbackEngine: req.FallbackEngine,
		Endpoint:       req.Endpoint,
		APIKey:         apiKey,
		ModelName:      req.ModelName,
		MaxPages:       req.MaxPages,
		TimeoutSec:     req.TimeoutSec,
	}.Normalize()

	effective, summary, ready := s.resolveEffectiveFromConfig(r.Context(), candidate)

	// Pure builtin or auto without external fallback configured.
	if effective.Mode == parser.PDFModeBuiltin || (effective.Mode == parser.PDFModeAuto && !ready) {
		msg := "内置纯 Go PDF 解析器就绪（支持坐标间距重构与双栏识别）"
		if effective.Mode == parser.PDFModeAuto {
			msg = "智能自适应就绪：" + summary
		}
		writeData(w, http.StatusOK, map[string]any{
			"ok":         true,
			"message":    msg,
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	testTarget := effective.Mode
	if testTarget == parser.PDFModeAuto {
		testTarget = effective.FallbackEngine
	}

	if testTarget == parser.PDFModeVLM {
		renderer := parser.DetectPDFRenderer()
		if renderer == "none" {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    "本机未检测到 PDF 页面渲染器（需 pdftoppm / mutool 或 macOS PDFKit）",
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		if effective.Endpoint == "" || effective.ModelName == "" {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    "请先填写 VLM 接口地址和模型名称",
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		probeCfg := llm.ModelConfig{
			Provider:  llm.ProviderOpenAICompatible,
			BaseURL:   strings.TrimSuffix(effective.Endpoint, "/chat/completions"),
			APIKey:    effective.APIKey,
			ModelName: effective.ModelName,
			Timeout:   20 * time.Second,
		}
		if err := s.llmClient.TestConnection(r.Context(), probeCfg); err != nil {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    fmt.Sprintf("VLM 视觉兜底连通性测试失败: %v", err),
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		writeData(w, http.StatusOK, map[string]any{
			"ok":         true,
			"message":    fmt.Sprintf("自适应就绪：视觉模型 %s 连通正常（渲染器：%s）", effective.ModelName, renderer),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	// MinerU / Docling HTTP service reachability probe.
	if effective.Endpoint == "" {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    "请先填写 MinerU / Docling 服务地址",
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	probeCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	probeReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, effective.Endpoint, nil)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    fmt.Sprintf("无效的服务地址: %v", err),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	if effective.APIKey != "" {
		probeReq.Header.Set("Authorization", "Bearer "+effective.APIKey)
	}
	probeClient := &http.Client{Timeout: 8 * time.Second}
	lowerEP := strings.ToLower(effective.Endpoint)
	if strings.Contains(lowerEP, "://localhost") || strings.Contains(lowerEP, "://127.0.0.1") {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		probeClient.Transport = tr
	}
	resp, err := probeClient.Do(probeReq)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    fmt.Sprintf("无法连接到解析服务: %v", err),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	_ = resp.Body.Close()
	ok := resp.StatusCode < 500 && resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden
	msg := fmt.Sprintf("自适应就绪：MinerU / Docling 服务可达（HTTP %d）", resp.StatusCode)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		msg = fmt.Sprintf("认证失败（HTTP %d），请检查 API Key", resp.StatusCode)
	} else if resp.StatusCode >= 500 {
		msg = fmt.Sprintf("解析服务异常（HTTP %d）", resp.StatusCode)
	}
	writeData(w, http.StatusOK, map[string]any{
		"ok":         ok,
		"message":    msg,
		"latency_ms": time.Since(start).Milliseconds(),
	})
}
