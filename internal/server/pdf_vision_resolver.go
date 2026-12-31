package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"payabase/internal/llm"
	"payabase/internal/parser"
)

// isLikelyVisionModel heuristically detects multimodal / vision-capable model IDs
// so adaptive PDF parsing prefers vision-capable models over text-only models (e.g. deepseek-chat).
func isLikelyVisionModel(modelName string) bool {
	m := strings.ToLower(strings.TrimSpace(modelName))
	if m == "" {
		return false
	}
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

// discoverVisionFallback resolves the active default model (or local Ollama model) so
// scanned/corrupted PDFs and extracted diagrams automatically reuse vision capabilities
// with zero extra configuration.
func (s *Server) discoverVisionFallback(ctx context.Context) (endpoint, modelName, apiKey, summary string, ok bool) {
	if parser.DetectPDFRenderer() == "none" {
		return "", "", "", "", false
	}

	// 1. Saved models: prefer the configured default vision model, then any vision model, then default/first model.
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

		for _, m := range saved {
			if m.IsDefault && isLikelyVisionModel(m.ModelName) {
				if ep, name, key, sum, ok := pickModel(m.ID); ok {
					return ep, name, key, sum, true
				}
			}
		}
		for _, m := range saved {
			if !m.IsDefault && isLikelyVisionModel(m.ModelName) {
				if ep, name, key, sum, ok := pickModel(m.ID); ok {
					return ep, name, key, sum, true
				}
			}
		}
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

	// 2. Local Ollama auto-discovery with short probe timeout (vision models preferred).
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

// resolveEffectivePDFParserConfig returns the runtime adaptive PDFParserConfig:
// pure-Go WASM PDFium by default, automatically associating the active vision model
// for scanned/garbled PDF fallback and extracted diagram semantic captioning.
func (s *Server) resolveEffectivePDFParserConfig(ctx context.Context) (parser.PDFParserConfig, string, bool) {
	cfg := (parser.PDFParserConfig{
		Mode:           parser.PDFModeAuto,
		FallbackEngine: parser.PDFFallbackAuto,
	}).Normalize()

	if ep, model, key, summary, ok := s.discoverVisionFallback(ctx); ok {
		cfg.FallbackEngine = parser.PDFFallbackVLM
		cfg.Endpoint = ep
		cfg.ModelName = model
		cfg.APIKey = key
		cfg.VisionBaseURL = ep
		cfg.VisionModel = model
		cfg.VisionAPIKey = key
		return cfg, summary + "（仅扫描/乱码自动触发）", true
	}
	return cfg, "普通电子版纯 Go 极速解析；当前未发现视觉模型（添加支持视觉的模型后自动解锁扫描件识别）", false
}
