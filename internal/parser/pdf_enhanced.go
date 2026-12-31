package parser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	PDFModeAuto    = "auto"    // Default: fast pure Go first, auto-upgrade to VLM when scanned/garbled/failed
	PDFModeBuiltin = "builtin" // Always pure Go only (never call external vision models)
	PDFModeVLM     = "vlm"     // Force Vision LLM (OpenAI-compatible multimodal chat/completions)

	PDFFallbackAuto = "auto" // Auto-discover available vision model
	PDFFallbackVLM  = "vlm"  // Explicitly use VLM when auto-upgrade triggers
	PDFFallbackNone = "none" // Never auto-upgrade
)

// PDFParserConfig configures the adaptive/enhanced PDF parser pipeline.
// Default Mode is "auto" (fast pure Go for clean digital PDFs, auto-escalate to VLM on scan/garble).
type PDFParserConfig struct {
	Mode           string `json:"mode"`                      // auto (default) | builtin | vlm
	FallbackEngine string `json:"fallback_engine"`           // auto | vlm | none (used in auto mode)
	Endpoint       string `json:"endpoint"`                  // OpenAI-compatible Base URL (VLM)
	APIKey         string `json:"api_key"`                   // Optional Bearer token
	ModelName      string `json:"model_name"`                // VLM model name (e.g. gpt-4o-mini, Qwen/Qwen2.5-VL-72B-Instruct)
	VisionBaseURL  string `json:"vision_base_url,omitempty"` // Optional vision model Base URL for enriching extracted PDF images/diagrams
	VisionModel    string `json:"vision_model,omitempty"`    // Optional vision model name for image semantic captions
	VisionAPIKey   string `json:"vision_api_key,omitempty"`  // Optional vision API key (falls back to APIKey if empty)
	MaxPages       int    `json:"max_pages"`                 // Safety cap for VLM page rendering (default 12)
	TimeoutSec     int    `json:"timeout_sec"`               // HTTP timeout in seconds (default 120)
}

// PDFQualityReport summarizes the fast built-in extraction health check used for adaptive routing.
type PDFQualityReport struct {
	TotalPages     int
	ExtractedPages int
	FailedPages    int
	CharCount      int
	GarbledCount   int
	GarbledRatio   float64
	GluedTokens    int
	NeedsUpgrade   bool
	Reason         string
}

// Normalize applies safe defaults to PDFParserConfig.
func (c PDFParserConfig) Normalize() PDFParserConfig {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	switch c.Mode {
	case PDFModeAuto, PDFModeBuiltin, PDFModeVLM:
	default:
		c.Mode = PDFModeAuto
	}
	c.FallbackEngine = strings.ToLower(strings.TrimSpace(c.FallbackEngine))
	switch c.FallbackEngine {
	case PDFFallbackAuto, PDFFallbackVLM, PDFFallbackNone:
	default:
		if c.Mode == PDFModeBuiltin {
			c.FallbackEngine = PDFFallbackNone
		} else {
			c.FallbackEngine = PDFFallbackAuto
		}
	}
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	c.ModelName = strings.TrimSpace(c.ModelName)
	c.VisionBaseURL = strings.TrimRight(strings.TrimSpace(c.VisionBaseURL), "/")
	c.VisionModel = strings.TrimSpace(c.VisionModel)
	if c.MaxPages <= 0 {
		c.MaxPages = 12
	}
	if c.MaxPages > 40 {
		c.MaxPages = 40
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = 120
	}
	if c.TimeoutSec > 600 {
		c.TimeoutSec = 600
	}
	return c
}

// DetectPDFRenderer reports the built-in cross-platform PDF-to-PNG renderer.
// With embedded WASM PDFium (wazero), rendering works out-of-the-box on Windows, macOS, and Linux.
func DetectPDFRenderer() string {
	return "pdfium_wasm"
}

var (
	pdfURLStripRe    = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	pdfGluedRunRe    = regexp.MustCompile(`[A-Za-z]{28,}`)
	pdfPageHeaderRe  = regexp.MustCompile(`(?m)^## 第 \d+ 页\s*$`)
	pdfMarkdownImgRe = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
)

// AssessPDFBuiltinQuality inspects pure-Go PDF extraction results in <1ms to decide
// whether a PDF is a clean digital document or needs adaptive escalation to VLM.
func AssessPDFBuiltinQuality(stats pdfExtractStats) PDFQualityReport {
	r := PDFQualityReport{
		TotalPages:     stats.TotalPages,
		ExtractedPages: stats.ExtractedPages,
		FailedPages:    len(stats.FailedPages),
	}

	if stats.DecodeFailed {
		r.NeedsUpgrade = true
		r.Reason = fmt.Sprintf("存在 %d 页字体/编码解析异常", len(stats.FailedPages))
		return r
	}

	body := pdfPageHeaderRe.ReplaceAllString(stats.Markdown, "")
	body = strings.TrimSpace(pdfMarkdownImgRe.ReplaceAllString(body, ""))
	if body == "" {
		// Include extracted diagram text when a page consists solely of labeled vector figures.
		var figParts []string
		for _, a := range stats.Assets {
			if s := strings.TrimSpace(a.FallbackText); s != "" {
				figParts = append(figParts, s)
			}
		}
		body = strings.TrimSpace(strings.Join(figParts, " "))
	}
	if body == "" || stats.ExtractedPages == 0 {
		r.NeedsUpgrade = true
		r.Reason = "纯扫描图片 PDF"
		return r
	}

	nonWS := 0
	garbled := 0
	for _, ch := range body {
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			continue
		}
		nonWS++
		if ch == '\ufffd' || (ch >= 0xE000 && ch <= 0xF8FF) {
			garbled++
		}
	}
	r.CharCount = nonWS
	r.GarbledCount = garbled
	if nonWS > 0 {
		r.GarbledRatio = float64(garbled) / float64(nonWS)
	}

	// Count abnormally glued pure-ASCII letter runs (>= 28 chars without spaces/hyphens),
	// a strong indicator of missing glyph widths in complex formula/academic PDFs.
	cleanedForGlued := pdfURLStripRe.ReplaceAllString(body, " ")
	r.GluedTokens = len(pdfGluedRunRe.FindAllString(cleanedForGlued, -1))

	switch {
	case stats.TotalPages >= 2 && (float64(stats.ExtractedPages)/float64(stats.TotalPages) < 0.5 || nonWS/stats.TotalPages < 35):
		r.NeedsUpgrade = true
		r.Reason = "图文扫描或文字极稀疏 PDF"
	case len(stats.FailedPages) > 0:
		r.NeedsUpgrade = true
		r.Reason = fmt.Sprintf("存在 %d 页字体解码异常", len(stats.FailedPages))
	case (garbled >= 4 && r.GarbledRatio >= 0.005) || garbled >= 12:
		r.NeedsUpgrade = true
		r.Reason = "检测到数学公式或字体乱码"
	case r.GluedTokens >= 3 || (r.GluedTokens >= 2 && nonWS < 4000):
		r.NeedsUpgrade = true
		r.Reason = "检测到复杂公式或英文排版粘连"
	}
	return r
}

func resolveAutoFallbackTarget(cfg PDFParserConfig) string {
	if cfg.FallbackEngine == PDFFallbackNone || cfg.Endpoint == "" || cfg.ModelName == "" {
		return ""
	}
	return PDFModeVLM
}

func reportProgress(cb func(done, total int, stage string), done, total int, stage string) {
	if cb != nil {
		cb(done, total, stage)
	}
}

func extractPDFEnhanced(
	ctx context.Context,
	_ string,
	data []byte,
	cfg PDFParserConfig,
	assetURLPrefix string,
	onProgress func(done, total int, stage string),
) (string, []ExtractedAsset, string, string, error) {
	cfg = cfg.Normalize()
	if ctx == nil {
		ctx = context.Background()
	}

	switch cfg.Mode {
	case PDFModeVLM:
		if cfg.Endpoint == "" || cfg.ModelName == "" {
			return "", nil, PDFModeVLM, "", errors.New("VLM 视觉解析模式需要配置接口地址与模型名称")
		}
		md, assets, err := parsePDFViaVLM(ctx, data, cfg, onProgress)
		return md, assets, PDFModeVLM, "已按配置使用视觉模型（VLM）解析", err
	case PDFModeBuiltin:
		reportProgress(onProgress, 0, 0, "正在提取 PDF 文本")
		stats, err := extractPDFMarkdownWithStats(data, assetURLPrefix, onProgress)
		if err == nil && len(stats.Assets) > 0 {
			stats.Markdown = enrichMarkdownWithImageDescriptions(ctx, stats.Markdown, stats.Assets, cfg, onProgress)
		}
		return stats.Markdown, stats.Assets, PDFModeBuiltin, "使用内置纯 Go 解析", err
	default:
		// PDFModeAuto: fast pure Go probe first, auto-upgrade to VLM only when needed.
		reportProgress(onProgress, 0, 0, "正在解析 PDF 文本")
		stats, builtinErr := extractPDFMarkdownWithStats(data, assetURLPrefix, onProgress)
		if builtinErr != nil && !stats.DecodeFailed {
			// Invalid/corrupt non-PDF file — fail fast without invoking external engines.
			return "", nil, PDFModeBuiltin, "", builtinErr
		}

		report := AssessPDFBuiltinQuality(stats)
		if !report.NeedsUpgrade {
			if len(stats.Assets) > 0 {
				stats.Markdown = enrichMarkdownWithImageDescriptions(ctx, stats.Markdown, stats.Assets, cfg, onProgress)
			}
			return stats.Markdown, stats.Assets, PDFModeBuiltin, "电子版文字清晰，已自动采用内置极速解析", nil
		}

		fallbackKind := resolveAutoFallbackTarget(cfg)
		if fallbackKind == "" {
			if builtinErr != nil {
				return "", nil, PDFModeBuiltin, "", builtinErr
			}
			if strings.TrimSpace(stats.Markdown) == "" {
				return "", nil, PDFModeBuiltin, "", nil
			}
			if len(stats.Assets) > 0 {
				stats.Markdown = enrichMarkdownWithImageDescriptions(ctx, stats.Markdown, stats.Assets, cfg, onProgress)
			}
			return stats.Markdown, stats.Assets, PDFModeBuiltin, fmt.Sprintf("检测到%s（未配置视觉兜底，已保留内置解析结果）", report.Reason), nil
		}

		const label = "视觉模型 VLM"
		enhMD, enhAssets, enhErr := parsePDFViaVLM(ctx, data, cfg, onProgress)
		if enhErr == nil && strings.TrimSpace(enhMD) != "" {
			return enhMD, enhAssets, fallbackKind, fmt.Sprintf("检测到%s，已自动切换 %s 完成解析", report.Reason, label), nil
		}

		// Graceful degradation: if built-in already extracted readable text, keep it instead of failing upload.
		if strings.TrimSpace(stats.Markdown) != "" {
			if len(stats.Assets) > 0 {
				stats.Markdown = enrichMarkdownWithImageDescriptions(ctx, stats.Markdown, stats.Assets, cfg, onProgress)
			}
			return stats.Markdown, stats.Assets, PDFModeBuiltin, fmt.Sprintf("检测到%s，但 %s 暂不可用，已自动回退内置解析", report.Reason, label), nil
		}
		if enhErr != nil {
			return "", nil, fallbackKind, "", fmt.Errorf("检测到%s，自动调用 %s 失败: %w", report.Reason, label, enhErr)
		}
		return "", nil, fallbackKind, "", nil
	}
}

func newPDFHTTPClient(endpoint string, timeout time.Duration) *http.Client {
	lower := strings.ToLower(strings.TrimSpace(endpoint))
	if strings.Contains(lower, "://localhost") || strings.Contains(lower, "://127.0.0.1") {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil // Avoid system proxy hijacking localhost Ollama / local VLM endpoints.
		return &http.Client{Timeout: timeout, Transport: tr}
	}
	return &http.Client{Timeout: timeout}
}
