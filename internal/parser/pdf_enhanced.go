package parser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	PDFModeAuto    = "auto"    // Default: fast pure Go first, auto-upgrade to MinerU/VLM when scanned/garbled/failed
	PDFModeBuiltin = "builtin" // Always pure Go only (never call external services)
	PDFModeMinerU  = "mineru"  // Force MinerU / Docling-Serve / compatible HTTP PDF-to-Markdown service
	PDFModeVLM     = "vlm"     // Force Vision LLM (OpenAI-compatible multimodal chat/completions)

	PDFFallbackAuto   = "auto"   // Auto-discover available vision model or configured endpoint
	PDFFallbackMinerU = "mineru" // Explicitly use MinerU / Docling when auto-upgrade triggers
	PDFFallbackVLM    = "vlm"    // Explicitly use VLM when auto-upgrade triggers
	PDFFallbackNone   = "none"   // Never auto-upgrade
)

// PDFParserConfig configures the adaptive/enhanced PDF parser pipeline.
// Default Mode is "auto" (fast pure Go for clean digital PDFs, auto-escalate on scan/garble).
type PDFParserConfig struct {
	Mode           string `json:"mode"`                      // auto (default) | builtin | mineru | vlm
	FallbackEngine string `json:"fallback_engine"`           // auto | mineru | vlm | none (used in auto mode)
	Endpoint       string `json:"endpoint"`                  // HTTP service URL (MinerU/Docling) or OpenAI-compatible Base URL (VLM)
	APIKey         string `json:"api_key"`                   // Optional Bearer token (never returned raw to frontend)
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
	case PDFModeAuto, PDFModeBuiltin, PDFModeMinerU, PDFModeVLM:
	default:
		c.Mode = PDFModeAuto
	}
	c.FallbackEngine = strings.ToLower(strings.TrimSpace(c.FallbackEngine))
	switch c.FallbackEngine {
	case PDFFallbackAuto, PDFFallbackMinerU, PDFFallbackVLM, PDFFallbackNone:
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
// whether a PDF is a clean digital document or needs adaptive escalation (MinerU / VLM).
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
	if cfg.FallbackEngine == PDFFallbackNone || cfg.Endpoint == "" {
		return ""
	}
	if cfg.FallbackEngine == PDFFallbackMinerU {
		return PDFModeMinerU
	}
	if cfg.FallbackEngine == PDFFallbackVLM {
		if cfg.ModelName != "" {
			return PDFModeVLM
		}
		return ""
	}
	// FallbackEngine == "auto": infer from configured fields.
	if cfg.ModelName != "" {
		return PDFModeVLM
	}
	return PDFModeMinerU
}

func reportProgress(cb func(done, total int, stage string), done, total int, stage string) {
	if cb != nil {
		cb(done, total, stage)
	}
}

func extractPDFEnhanced(
	ctx context.Context,
	filename string,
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
	case PDFModeMinerU:
		if cfg.Endpoint == "" {
			return "", nil, PDFModeMinerU, "", errors.New("未配置 MinerU / Docling HTTP 解析服务地址")
		}
		reportProgress(onProgress, 0, 0, "正在版面增强解析")
		md, assets, err := parsePDFViaHTTPService(ctx, filename, data, cfg, assetURLPrefix)
		return md, assets, PDFModeMinerU, "已按配置使用 MinerU / Docling 解析", err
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
		// PDFModeAuto: fast pure Go probe first, auto-upgrade only when needed.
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
			return stats.Markdown, stats.Assets, PDFModeBuiltin, fmt.Sprintf("检测到%s（未配置增强兜底，已保留内置解析结果）", report.Reason), nil
		}

		var (
			enhMD     string
			enhAssets []ExtractedAsset
			enhErr    error
			label     string
		)
		if fallbackKind == PDFModeMinerU {
			label = "MinerU / Docling"
			reportProgress(onProgress, 0, 0, "正在版面增强解析")
			enhMD, enhAssets, enhErr = parsePDFViaHTTPService(ctx, filename, data, cfg, assetURLPrefix)
		} else {
			label = "视觉模型 VLM"
			enhMD, enhAssets, enhErr = parsePDFViaVLM(ctx, data, cfg, onProgress)
		}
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

// ==================== Mode 2: MinerU / Docling-Serve HTTP Bridge ====================

var dataURIImgRe = regexp.MustCompile(`!\[([^\]]*)\]\((data:image/([a-zA-Z0-9+.-]+);base64,([A-Za-z0-9+/=\s]+))\)`)

// parsePDFViaHTTPService posts the PDF file to a MinerU (`file_parse`), Docling-Serve
// (`/v1/convert/file`), or generic PDF-to-Markdown HTTP endpoint, and externalizes any
// returned images into local ExtractedAssets so SQLite never stores raw base64 blobs.
func parsePDFViaHTTPService(
	ctx context.Context,
	filename string,
	data []byte,
	cfg PDFParserConfig,
	assetURLPrefix string,
) (string, []ExtractedAsset, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	// Docling-Serve expects "files", MinerU / generic endpoints accept "files" or "file".
	fieldName := "files"
	if strings.Contains(strings.ToLower(cfg.Endpoint), "/convert/file") && !strings.Contains(strings.ToLower(cfg.Endpoint), "/files") {
		fieldName = "files"
	}
	fw, err := mw.CreateFormFile(fieldName, filepath.Base(filename))
	if err != nil {
		return "", nil, err
	}
	if _, err := fw.Write(data); err != nil {
		return "", nil, err
	}
	// Request extracted images and markdown output for MinerU-compatible endpoints.
	_ = mw.WriteField("return_md", "true")
	_ = mw.WriteField("return_images", "true")
	_ = mw.WriteField("to_formats", "md")
	_ = mw.WriteField("image_export_mode", "embedded")
	if err := mw.Close(); err != nil {
		return "", nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.Endpoint, &body)
	if err != nil {
		return "", nil, fmt.Errorf("构造 PDF 解析请求失败: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	client := newPDFHTTPClient(cfg.Endpoint, time.Duration(cfg.TimeoutSec)*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("调用外部 PDF 解析服务失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", nil, fmt.Errorf("读取 PDF 解析响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if len(msg) > 240 {
			msg = msg[:240] + "..."
		}
		return "", nil, fmt.Errorf("PDF 解析服务返回 HTTP %d: %s", resp.StatusCode, msg)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	var mdText string
	var rawImages map[string]string

	if strings.Contains(ct, "text/markdown") || strings.Contains(ct, "text/plain") {
		mdText = string(respBytes)
	} else {
		var payload map[string]any
		if err := json.Unmarshal(respBytes, &payload); err != nil {
			// Fall back to treating raw body as markdown if non-JSON.
			mdText = string(respBytes)
		} else {
			mdText, rawImages = extractMarkdownFromServiceJSON(payload)
		}
	}

	mdText = normalizeHTMLImages(normalizeText(mdText))
	if strings.TrimSpace(mdText) == "" {
		return "", nil, errors.New("外部 PDF 解析服务未返回有效 Markdown 内容")
	}

	mdText, assets := externalizeMarkdownImages(mdText, rawImages, assetURLPrefix)
	return mdText, assets, nil
}

// extractMarkdownFromServiceJSON supports Docling-Serve, MinerU file_parse, and simple {markdown} schemas.
func extractMarkdownFromServiceJSON(payload map[string]any) (string, map[string]string) {
	images := make(map[string]string)

	// 1. Direct fields: {"markdown": "..."} or {"md_content": "..."}
	for _, k := range []string{"markdown", "md_content", "content"} {
		if s, ok := payload[k].(string); ok && strings.TrimSpace(s) != "" {
			collectImageMap(payload["images"], images)
			return s, images
		}
	}

	// 2. Docling-Serve: {"document": {"md_content": "..."}}
	if docObj, ok := payload["document"].(map[string]any); ok {
		for _, k := range []string{"md_content", "markdown", "text_content"} {
			if s, ok := docObj[k].(string); ok && strings.TrimSpace(s) != "" {
				collectImageMap(docObj["images"], images)
				return s, images
			}
		}
	}

	// 3. MinerU file_parse: {"results": {"<docname>": {"md_content": "...", "images": {...}}}}
	if resultsObj, ok := payload["results"].(map[string]any); ok {
		for _, v := range resultsObj {
			if entry, ok := v.(map[string]any); ok {
				for _, k := range []string{"md_content", "markdown"} {
					if s, ok := entry[k].(string); ok && strings.TrimSpace(s) != "" {
						collectImageMap(entry["images"], images)
						return s, images
					}
				}
			}
		}
	}

	// 4. Nested {"data": {"markdown": "..."}}
	if dataObj, ok := payload["data"].(map[string]any); ok {
		return extractMarkdownFromServiceJSON(dataObj)
	}

	return "", images
}

func collectImageMap(raw any, dst map[string]string) {
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for k, v := range m {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			dst[k] = s
		}
	}
}

func externalizeMarkdownImages(md string, rawImages map[string]string, urlPrefix string) (string, []ExtractedAsset) {
	urlPrefix = strings.TrimRight(strings.TrimSpace(urlPrefix), "/")
	var assets []ExtractedAsset

	buildURL := func(safeName string) string {
		if urlPrefix != "" {
			return urlPrefix + "/" + safeName
		}
		return "assets/" + safeName
	}

	// 1. Decode images returned as {originalName: base64OrDataURI} (MinerU style).
	if len(rawImages) > 0 {
		keys := make([]string, 0, len(rawImages))
		for k := range rawImages {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, origName := range keys {
			b64 := strings.TrimSpace(rawImages[origName])
			ext := strings.ToLower(path.Ext(origName))
			if strings.HasPrefix(b64, "data:image/") {
				if comma := strings.IndexByte(b64, ','); comma > 0 {
					header := b64[:comma]
					b64 = b64[comma+1:]
					if ext == "" {
						ext = extFromDataURIHeader(header)
					}
				}
			}
			if ext == "" {
				ext = ".png"
			}
			mime, ok := webImageMIME(ext)
			if !ok {
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(b64, "\n", ""))
			if err != nil || len(decoded) == 0 || len(decoded) > maxDocxAssetBytes {
				continue
			}
			safeName := fmt.Sprintf("img_%02d%s", len(assets)+1, ext)
			assets = append(assets, ExtractedAsset{
				Filename: safeName,
				MIMEType: mime,
				Data:     decoded,
			})
			targetURL := buildURL(safeName)
			// Replace common relative path forms like images/<name> or ./<name> or <name>.
			baseName := path.Base(origName)
			for _, candidate := range []string{origName, "images/" + baseName, "./images/" + baseName, "./" + baseName, baseName} {
				if candidate != "" {
					md = strings.ReplaceAll(md, "("+candidate+")", "("+targetURL+")")
				}
			}
		}
	}

	// 2. Externalize inline data:image/...;base64,... inside Markdown (Docling-Serve style).
	md = dataURIImgRe.ReplaceAllStringFunc(md, func(match string) string {
		sm := dataURIImgRe.FindStringSubmatch(match)
		if len(sm) < 5 {
			return match
		}
		alt := sm[1]
		subtype := strings.ToLower(sm[3])
		b64 := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, sm[4])
		ext := extFromImageSubtype(subtype)
		mime, ok := webImageMIME(ext)
		if !ok {
			return match
		}
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(decoded) == 0 || len(decoded) > maxDocxAssetBytes {
			return match
		}
		safeName := fmt.Sprintf("img_%02d%s", len(assets)+1, ext)
		assets = append(assets, ExtractedAsset{
			Filename: safeName,
			MIMEType: mime,
			Data:     decoded,
		})
		return fmt.Sprintf("![%s](%s)", alt, buildURL(safeName))
	})

	return md, assets
}

func extFromDataURIHeader(header string) string {
	h := strings.ToLower(header)
	switch {
	case strings.Contains(h, "image/jpeg"), strings.Contains(h, "image/jpg"):
		return ".jpg"
	case strings.Contains(h, "image/webp"):
		return ".webp"
	case strings.Contains(h, "image/gif"):
		return ".gif"
	case strings.Contains(h, "image/svg"):
		return ".svg"
	default:
		return ".png"
	}
}

func extFromImageSubtype(sub string) string {
	switch sub {
	case "jpeg", "jpg":
		return ".jpg"
	case "webp":
		return ".webp"
	case "gif":
		return ".gif"
	case "svg+xml", "svg":
		return ".svg"
	default:
		return ".png"
	}
}

// ==================== Mode 3: Vision LLM (VLM) Page-to-Markdown ====================

const vlmPageSystemPrompt = `你是一个高精度文档版面解析引擎。请将输入的单页 PDF 图像准确还原为干净、结构化的 Markdown：
1. 严格按自然阅读顺序（正确处理双栏排版）逐字还原所有可见文字，严禁凭空编造未出现的内容。
2. 标题用 Markdown 级别（### / ####）还原；表格用标准 GFM Markdown 表格还原；数学公式用标准 LaTeX（$...$ 或 $$...$$）还原。
3. 如果页面包含架构图、曲线图、流程示意图或截图，请在对应位置输出简洁客观的图注块：> **[图示说明]** 描述图中的核心组件、坐标轴趋势或流程关系，便于后续全文检索。
4. 忽略页眉页脚装饰线；直接输出 Markdown 正文，不要加多余解释或外层代码块围栏。`

const vlmMaxConcurrency = 3
const vlmMaxEnrichImages = 12

const vlmImageCaptionPrompt = `用简洁客观的中文描述这张图片/架构图/图表的核心内容：1）图表主题与类型；2）所有关键模块、层级、数据与箭头流向关系；不要编造图中不存在的信息，控制在 180 字以内。`

var errVisionModelUnsupported = errors.New("vision unsupported by model")

// enrichMarkdownWithImageDescriptions calls the configured vision model concurrently (max 3,
// capped at the first 12 valid images) to generate objective Chinese semantic captions and
// appends `> **图示解析**：...` directly below each corresponding Markdown image line so
// diagrams become searchable in FTS5 and readable by text-only LLMs.
// Any failure or timeout silently skips that image without failing document parsing.
func enrichMarkdownWithImageDescriptions(
	ctx context.Context,
	md string,
	assets []ExtractedAsset,
	cfg PDFParserConfig,
	onProgress func(done, total int, stage string),
) string {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.VisionBaseURL), "/")
	model := strings.TrimSpace(cfg.VisionModel)
	if len(assets) == 0 || strings.TrimSpace(md) == "" {
		return md
	}
	if baseURL == "" || model == "" {
		// No vision model configured: still append vector-figure fallback text so FTS5 indexes diagram labels.
		return appendFallbackImageTexts(md, assets, nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	targets := make([]ExtractedAsset, 0, min(len(assets), vlmMaxEnrichImages))
	for _, a := range assets {
		if a.Filename == "" || len(a.Data) == 0 {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(a.MIMEType), "image/") {
			continue
		}
		targets = append(targets, a)
		if len(targets) >= vlmMaxEnrichImages {
			break
		}
	}
	if len(targets) == 0 {
		return md
	}

	visionCfg := cfg
	visionCfg.Endpoint = baseURL
	visionCfg.ModelName = model
	if strings.TrimSpace(cfg.VisionAPIKey) != "" {
		visionCfg.APIKey = cfg.VisionAPIKey
	}
	if visionCfg.TimeoutSec <= 0 || visionCfg.TimeoutSec > 45 {
		visionCfg.TimeoutSec = 45
	}

	total := len(targets)
	reportProgress(onProgress, 0, total, fmt.Sprintf("正在理解第 0/%d 张图示", total))

	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu           sync.Mutex
		descriptions = make(map[string]string, total)
		completed    atomic.Int32
		wg           sync.WaitGroup
	)
	sem := make(chan struct{}, vlmMaxConcurrency)

	for idx, asset := range targets {
		wg.Add(1)
		go func(i int, a ExtractedAsset) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-workCtx.Done():
				return
			}
			if workCtx.Err() != nil {
				return
			}

			desc, err := callVisionModelForImageCaption(workCtx, a, i+1, visionCfg)
			done := int(completed.Add(1))
			if err != nil {
				if errors.Is(err, errVisionModelUnsupported) {
					// Short-circuit remaining calls cleanly when the configured model is text-only.
					cancel()
					return
				}
				reportProgress(onProgress, done, total, fmt.Sprintf("正在理解第 %d/%d 张图示", done, total))
				return
			}
			cleaned := cleanImageCaptionText(desc)
			if cleaned != "" {
				mu.Lock()
				descriptions[a.Filename] = cleaned
				mu.Unlock()
			}
			reportProgress(onProgress, done, total, fmt.Sprintf("正在理解第 %d/%d 张图示", done, total))
		}(idx, asset)
	}
	wg.Wait()

	return appendFallbackImageTexts(md, assets, descriptions)
}

// appendFallbackImageTexts injects VLM captions (`> **图示解析**：...`) where available,
// and falls back to `> **图内文字**：...` for cropped vector figures that have FallbackText
// whenever VLM is unconfigured or did not return a caption for that image.
func appendFallbackImageTexts(md string, assets []ExtractedAsset, vlmDescriptions map[string]string) string {
	if strings.TrimSpace(md) == "" || (len(vlmDescriptions) == 0 && len(assets) == 0) {
		return md
	}

	annotations := make(map[string]string, len(assets))
	for _, a := range assets {
		if a.Filename == "" {
			continue
		}
		if desc := strings.TrimSpace(vlmDescriptions[a.Filename]); desc != "" {
			annotations[a.Filename] = "> **图示解析**：" + desc
		} else if fb := strings.TrimSpace(a.FallbackText); fb != "" {
			annotations[a.Filename] = "> **图内文字**：" + fb
		}
	}
	// Also include any VLM descriptions keyed by filename even if assets order differed.
	for fname, desc := range vlmDescriptions {
		if fname != "" && strings.TrimSpace(desc) != "" {
			annotations[fname] = "> **图示解析**：" + strings.TrimSpace(desc)
		}
	}
	if len(annotations) == 0 {
		return md
	}

	lines := strings.Split(md, "\n")
	out := make([]string, 0, len(lines)+len(annotations))
	for _, line := range lines {
		out = append(out, line)
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "![") {
			continue
		}
		for fname, note := range annotations {
			if strings.HasSuffix(trimmed, "/"+fname+")") || strings.HasSuffix(trimmed, "("+fname+")") {
				out = append(out, note)
				break
			}
		}
	}
	return strings.Join(out, "\n")
}

func callVisionModelForImageCaption(
	ctx context.Context,
	asset ExtractedAsset,
	seq int,
	cfg PDFParserConfig,
) (string, error) {
	endpoint := cfg.Endpoint
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint = strings.TrimRight(endpoint, "/") + "/chat/completions"
	}

	mime := asset.MIMEType
	if mime == "" {
		mime = "image/png"
	}
	dataURI := fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(asset.Data))
	reqPayload := map[string]any{
		"model":       cfg.ModelName,
		"temperature": 0.1,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "text",
						"text": vlmImageCaptionPrompt,
					},
					{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(reqPayload)
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PayaBase/2.0")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if isOpenCodeEndpoint(endpoint) {
		req.Header.Set("x-opencode-session", fmt.Sprintf("ses_img_%d_%d", time.Now().UnixNano(), seq))
	}

	client := newPDFHTTPClient(endpoint, time.Duration(cfg.TimeoutSec)*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if isVisionUnsupportedResponse(resp.StatusCode, msg) {
			return "", errVisionModelUnsupported
		}
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", errors.New("invalid vision caption response")
	}
	return extractVLMMessageText(parsed.Choices[0].Message.Content), nil
}

func cleanImageCaptionText(raw string) string {
	s := strings.TrimSpace(stripOuterMarkdownFence(raw))
	if s == "" {
		return ""
	}
	s = strings.TrimLeft(s, "> ")
	for _, prefix := range []string{"**图示解析**：", "**图示解析**:", "图示解析：", "图示解析:"} {
		s = strings.TrimPrefix(s, prefix)
	}
	parts := strings.Fields(strings.ReplaceAll(s, "\r", "\n"))
	return strings.TrimSpace(strings.Join(parts, " "))
}

func parsePDFViaVLM(
	ctx context.Context,
	data []byte,
	cfg PDFParserConfig,
	onProgress func(done, total int, stage string),
) (string, []ExtractedAsset, error) {
	reportProgress(onProgress, 0, 0, "正在渲染 PDF 页面")
	pagePNGs, totalPages, err := renderPDFPagesToPNG(ctx, data, cfg.MaxPages)
	if err != nil {
		return "", nil, err
	}
	if len(pagePNGs) == 0 {
		return "", nil, errors.New("未能从 PDF 渲染出有效页面图像")
	}

	renderTotal := len(pagePNGs)
	reportProgress(onProgress, 0, renderTotal, fmt.Sprintf("正在视觉解析第 0/%d 页", renderTotal))

	pageResults := make([]string, renderTotal)
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, vlmMaxConcurrency)
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	var completed atomic.Int32

	for idx, pngBytes := range pagePNGs {
		wg.Add(1)
		go func(i int, png []byte) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-workCtx.Done():
				return
			}
			if workCtx.Err() != nil {
				return
			}
			pageNo := i + 1
			md, callErr := callVisionModelForPage(workCtx, png, pageNo, totalPages, cfg)
			if callErr != nil {
				errOnce.Do(func() {
					firstErr = fmt.Errorf("VLM 解析第 %d 页失败: %w", pageNo, callErr)
					cancel()
				})
				return
			}
			pageResults[i] = strings.TrimSpace(stripOuterMarkdownFence(md))
			done := int(completed.Add(1))
			reportProgress(onProgress, done, renderTotal, fmt.Sprintf("正在视觉解析第 %d/%d 页", done, renderTotal))
		}(idx, pngBytes)
	}
	wg.Wait()

	if firstErr != nil {
		return "", nil, firstErr
	}

	var sections []string
	for idx, md := range pageResults {
		if md == "" {
			continue
		}
		pageNo := idx + 1
		if totalPages > 1 {
			sections = append(sections, fmt.Sprintf("## 第 %d 页\n\n%s", pageNo, md))
		} else {
			sections = append(sections, md)
		}
	}

	if totalPages > len(pagePNGs) {
		sections = append(sections, fmt.Sprintf("> 注：当前文档共 %d 页，按 VLM 解析页数上限已解析前 %d 页。", totalPages, len(pagePNGs)))
	}

	return strings.Join(sections, "\n\n"), nil, nil
}

func callVisionModelForPage(
	ctx context.Context,
	pngBytes []byte,
	pageNo int,
	totalPages int,
	cfg PDFParserConfig,
) (string, error) {
	endpoint := cfg.Endpoint
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint = strings.TrimRight(endpoint, "/") + "/chat/completions"
	}

	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	reqPayload := map[string]any{
		"model":       cfg.ModelName,
		"temperature": 0.1,
		"messages": []map[string]any{
			{
				"role":    "system",
				"content": vlmPageSystemPrompt,
			},
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "text",
						"text": fmt.Sprintf("请将这第 %d/%d 页 PDF 图像转换为准确、完整的 Markdown。", pageNo, totalPages),
					},
					{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(reqPayload)
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PayaBase/2.0")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if isOpenCodeEndpoint(endpoint) {
		req.Header.Set("x-opencode-session", fmt.Sprintf("ses_pdf_%d_p%d", time.Now().UnixNano(), pageNo))
	}

	client := newPDFHTTPClient(endpoint, time.Duration(cfg.TimeoutSec)*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if isVisionUnsupportedResponse(resp.StatusCode, msg) {
			return "", fmt.Errorf("当前默认模型（%s）不支持识图，请在「模型与连接设置」切换支持视觉的多模态模型后重试", cfg.ModelName)
		}
		if len(msg) > 220 {
			msg = msg[:220] + "..."
		}
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("解析 VLM JSON 失败: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("VLM 返回空 choices")
	}
	return extractVLMMessageText(parsed.Choices[0].Message.Content), nil
}

// extractVLMMessageText supports both string content and OpenAI-compatible content part arrays.
func extractVLMMessageText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var asStr string
	if err := json.Unmarshal(trimmed, &asStr); err == nil {
		return asStr
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(trimmed, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Text != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	return ""
}

func stripOuterMarkdownFence(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return t
	}
	firstNL := strings.IndexByte(t, '\n')
	if firstNL < 0 {
		return t
	}
	if strings.HasSuffix(t, "```") {
		inner := t[firstNL+1 : len(t)-3]
		return strings.TrimSpace(inner)
	}
	return t
}

// renderPDFPagesToPNG converts up to maxPages of a PDF into white-background PNG byte slices
// at 150 DPI using embedded WASM PDFium (zero external CLI dependencies across OSes).
func renderPDFPagesToPNG(ctx context.Context, data []byte, maxPages int) ([][]byte, int, error) {
	return renderPDFPagesWithPDFium(ctx, data, maxPages)
}

func probePDFPageCount(data []byte) int {
	return probePDFPageCountWithPDFium(data)
}

func isOpenCodeEndpoint(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai")
}

func isVisionUnsupportedResponse(statusCode int, body string) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(body)
	for _, needle := range []string{
		"image_url",
		"does not support image",
		"not support image",
		"does not support vision",
		"not support vision",
		"multimodal",
		"unknown variant",
		"content must be a string",
		"expected a string",
		"cannot read image",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func newPDFHTTPClient(endpoint string, timeout time.Duration) *http.Client {
	lower := strings.ToLower(strings.TrimSpace(endpoint))
	if strings.Contains(lower, "://localhost") || strings.Contains(lower, "://127.0.0.1") {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil // Avoid system proxy hijacking localhost Ollama / MinerU / Docling.
		return &http.Client{Timeout: timeout, Transport: tr}
	}
	return &http.Client{Timeout: timeout}
}
