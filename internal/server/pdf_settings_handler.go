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
	Endpoint        string `json:"endpoint"`
	APIKeyEncrypted string `json:"api_key_encrypted,omitempty"` // base64 of AES-GCM ciphertext
	ModelName       string `json:"model_name"`
	MaxPages        int    `json:"max_pages"`
	TimeoutSec      int    `json:"timeout_sec"`
}

// PDFParserConfigView is the safe public representation returned to the frontend.
type PDFParserConfigView struct {
	Mode        string `json:"mode"`
	Endpoint    string `json:"endpoint"`
	ModelName   string `json:"model_name"`
	MaxPages    int    `json:"max_pages"`
	TimeoutSec  int    `json:"timeout_sec"`
	HasAPIKey   bool   `json:"has_api_key"`
	PDFRenderer string `json:"pdf_renderer"` // pdftoppm | mutool | macos_pdfkit | none
}

type updatePDFParserRequest struct {
	Mode       string  `json:"mode"`
	Endpoint   string  `json:"endpoint"`
	APIKey     *string `json:"api_key"` // nil = keep existing; "" = clear; non-empty = update
	ModelName  string  `json:"model_name"`
	MaxPages   int     `json:"max_pages"`
	TimeoutSec int     `json:"timeout_sec"`
}

func (s *Server) loadStoredPDFParserConfig(ctx context.Context) storedPDFParserConfig {
	raw, ok, err := s.store.GetSetting(ctx, pdfParserSettingKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		def := (parser.PDFParserConfig{}).Normalize()
		return storedPDFParserConfig{
			Mode:       def.Mode,
			MaxPages:   def.MaxPages,
			TimeoutSec: def.TimeoutSec,
		}
	}
	var st storedPDFParserConfig
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		def := (parser.PDFParserConfig{}).Normalize()
		return storedPDFParserConfig{
			Mode:       def.Mode,
			MaxPages:   def.MaxPages,
			TimeoutSec: def.TimeoutSec,
		}
	}
	norm := parser.PDFParserConfig{
		Mode:       st.Mode,
		Endpoint:   st.Endpoint,
		ModelName:  st.ModelName,
		MaxPages:   st.MaxPages,
		TimeoutSec: st.TimeoutSec,
	}.Normalize()
	st.Mode = norm.Mode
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
		Mode:       st.Mode,
		Endpoint:   st.Endpoint,
		APIKey:     apiKey,
		ModelName:  st.ModelName,
		MaxPages:   st.MaxPages,
		TimeoutSec: st.TimeoutSec,
	}.Normalize()
}

func (s *Server) handleGetPDFParserSettings(w http.ResponseWriter, r *http.Request) {
	st := s.loadStoredPDFParserConfig(r.Context())
	writeData(w, http.StatusOK, PDFParserConfigView{
		Mode:        st.Mode,
		Endpoint:    st.Endpoint,
		ModelName:   st.ModelName,
		MaxPages:    st.MaxPages,
		TimeoutSec:  st.TimeoutSec,
		HasAPIKey:   st.APIKeyEncrypted != "",
		PDFRenderer: parser.DetectPDFRenderer(),
	})
}

func (s *Server) handleUpdatePDFParserSettings(w http.ResponseWriter, r *http.Request) {
	var req updatePDFParserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	prev := s.loadStoredPDFParserConfig(r.Context())
	norm := parser.PDFParserConfig{
		Mode:       req.Mode,
		Endpoint:   req.Endpoint,
		ModelName:  req.ModelName,
		MaxPages:   req.MaxPages,
		TimeoutSec: req.TimeoutSec,
	}.Normalize()

	if norm.Mode == parser.PDFModeMinerU && norm.Endpoint == "" {
		writeError(w, http.StatusBadRequest, "MinerU / Docling 模式需要填写服务地址")
		return
	}
	if norm.Mode == parser.PDFModeVLM && (norm.Endpoint == "" || norm.ModelName == "") {
		writeError(w, http.StatusBadRequest, "VLM 视觉解析模式需要填写接口地址与模型名称")
		return
	}

	next := storedPDFParserConfig{
		Mode:            norm.Mode,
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

	writeData(w, http.StatusOK, PDFParserConfigView{
		Mode:        next.Mode,
		Endpoint:    next.Endpoint,
		ModelName:   next.ModelName,
		MaxPages:    next.MaxPages,
		TimeoutSec:  next.TimeoutSec,
		HasAPIKey:   next.APIKeyEncrypted != "",
		PDFRenderer: parser.DetectPDFRenderer(),
	})
}

func (s *Server) handleTestPDFParserSettings(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var req updatePDFParserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	norm := parser.PDFParserConfig{
		Mode:       req.Mode,
		Endpoint:   req.Endpoint,
		ModelName:  req.ModelName,
		MaxPages:   req.MaxPages,
		TimeoutSec: req.TimeoutSec,
	}.Normalize()

	if norm.Mode == parser.PDFModeBuiltin {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         true,
			"message":    "内置纯 Go 轻量 PDF 解析器就绪（支持坐标间距重构与零外部依赖）",
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	apiKey := ""
	if req.APIKey != nil {
		apiKey = strings.TrimSpace(*req.APIKey)
	} else {
		apiKey = s.loadPDFParserConfig(r.Context()).APIKey
	}

	if norm.Mode == parser.PDFModeVLM {
		renderer := parser.DetectPDFRenderer()
		if renderer == "none" {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    "本机未检测到 PDF 页面渲染器（需 pdftoppm / mutool 或 macOS PDFKit）",
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		if norm.Endpoint == "" || norm.ModelName == "" {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    "请先填写 VLM 接口地址和模型名称",
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		// Probe OpenAI-compatible VLM endpoint with a minimal text ping.
		probeCfg := llm.ModelConfig{
			Provider:  llm.ProviderOpenAICompatible,
			BaseURL:   strings.TrimSuffix(norm.Endpoint, "/chat/completions"),
			APIKey:    apiKey,
			ModelName: norm.ModelName,
			Timeout:   20 * time.Second,
		}
		if err := s.llmClient.TestConnection(r.Context(), probeCfg); err != nil {
			writeData(w, http.StatusOK, map[string]any{
				"ok":         false,
				"message":    fmt.Sprintf("VLM 模型连通性测试失败: %v", err),
				"latency_ms": time.Since(start).Milliseconds(),
			})
			return
		}
		writeData(w, http.StatusOK, map[string]any{
			"ok":         true,
			"message":    fmt.Sprintf("VLM 连接正常（本地页面渲染器：%s）", renderer),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	// MinerU / Docling HTTP service reachability probe (HEAD/GET against host root or /health).
	if norm.Endpoint == "" {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    "请先填写 MinerU / Docling 服务地址",
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}

	probeURL := norm.Endpoint
	probeCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	probeReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, probeURL, nil)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    fmt.Sprintf("无效的服务地址: %v", err),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	if apiKey != "" {
		probeReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(probeReq)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{
			"ok":         false,
			"message":    fmt.Sprintf("无法连接到解析服务: %v", err),
			"latency_ms": time.Since(start).Milliseconds(),
		})
		return
	}
	_ = resp.Body.Close()
	// HTTP 200 or 405 (POST-only parse endpoint) both confirm the HTTP service is reachable.
	ok := resp.StatusCode < 500 && resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden
	msg := fmt.Sprintf("服务可达（HTTP %d）", resp.StatusCode)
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
