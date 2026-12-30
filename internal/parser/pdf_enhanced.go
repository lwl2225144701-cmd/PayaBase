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
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ledongthuc/pdf"
)

const (
	PDFModeBuiltin = "builtin"
	PDFModeMinerU  = "mineru" // MinerU / Docling-Serve / compatible HTTP PDF-to-Markdown service
	PDFModeVLM     = "vlm"    // Vision LLM (OpenAI-compatible multimodal chat/completions)
)

// PDFParserConfig configures the optional enhanced PDF parser pipeline.
// Default Mode is "builtin" (zero-dependency pure Go).
type PDFParserConfig struct {
	Mode       string `json:"mode"`        // builtin | mineru | vlm
	Endpoint   string `json:"endpoint"`    // HTTP service URL (MinerU/Docling) or OpenAI-compatible Base URL (VLM)
	APIKey     string `json:"api_key"`     // Optional Bearer token (never returned raw to frontend)
	ModelName  string `json:"model_name"`  // VLM model name (e.g. gpt-4o-mini, Qwen/Qwen2.5-VL-72B-Instruct)
	MaxPages   int    `json:"max_pages"`   // Safety cap for VLM page rendering (default 12)
	TimeoutSec int    `json:"timeout_sec"` // HTTP timeout in seconds (default 120)
}

// Normalize applies safe defaults to PDFParserConfig.
func (c PDFParserConfig) Normalize() PDFParserConfig {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	switch c.Mode {
	case PDFModeMinerU, PDFModeVLM:
	default:
		c.Mode = PDFModeBuiltin
	}
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	c.ModelName = strings.TrimSpace(c.ModelName)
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

// DetectPDFRenderer reports which local PDF-to-PNG renderer is available for VLM mode.
func DetectPDFRenderer() string {
	if _, err := exec.LookPath("pdftoppm"); err == nil {
		return "pdftoppm"
	}
	if _, err := exec.LookPath("mutool"); err == nil {
		return "mutool"
	}
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("swift"); err == nil {
			return "macos_pdfkit"
		}
	}
	return "none"
}

func extractPDFEnhanced(
	ctx context.Context,
	filename string,
	data []byte,
	cfg PDFParserConfig,
	assetURLPrefix string,
) (string, []ExtractedAsset, error) {
	cfg = cfg.Normalize()
	if ctx == nil {
		ctx = context.Background()
	}

	switch cfg.Mode {
	case PDFModeMinerU:
		if cfg.Endpoint == "" {
			return "", nil, errors.New("未配置 MinerU / Docling HTTP 解析服务地址")
		}
		return parsePDFViaHTTPService(ctx, filename, data, cfg, assetURLPrefix)
	case PDFModeVLM:
		if cfg.Endpoint == "" || cfg.ModelName == "" {
			return "", nil, errors.New("VLM 视觉解析模式需要配置接口地址与模型名称")
		}
		return parsePDFViaVLM(ctx, data, cfg)
	default:
		md, err := extractPDFMarkdown(data)
		return md, nil, err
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

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSec) * time.Second}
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

func parsePDFViaVLM(ctx context.Context, data []byte, cfg PDFParserConfig) (string, []ExtractedAsset, error) {
	pagePNGs, totalPages, err := renderPDFPagesToPNG(ctx, data, cfg.MaxPages)
	if err != nil {
		return "", nil, err
	}
	if len(pagePNGs) == 0 {
		return "", nil, errors.New("未能从 PDF 渲染出有效页面图像")
	}

	pageResults := make([]string, len(pagePNGs))
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, vlmMaxConcurrency)
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error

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
		sections = append(sections, fmt.Sprintf("> 注：当前文档共 %d 页，按 VLM 解析页数上限已解析前 %d 页（可在「设置 → PDF 增强解析」调整页数上限）。", totalPages, len(pagePNGs)))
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
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	client := &http.Client{Timeout: time.Duration(cfg.TimeoutSec) * time.Second}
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

// renderPDFPagesToPNG converts up to maxPages of a PDF into PNG byte slices using
// pdftoppm, mutool, or macOS built-in PDFKit (via swift) with zero external install on macOS.
func renderPDFPagesToPNG(ctx context.Context, data []byte, maxPages int) ([][]byte, int, error) {
	renderer := DetectPDFRenderer()
	if renderer == "none" {
		return nil, 0, errors.New("未找到本地 PDF 渲染工具（需 pdftoppm / mutool，或在 macOS 下使用内置 Swift PDFKit）")
	}

	tmpDir, err := os.MkdirTemp("", "payabase-pdf-render-*")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(tmpDir)

	pdfPath := filepath.Join(tmpDir, "input.pdf")
	if err := os.WriteFile(pdfPath, data, 0o600); err != nil {
		return nil, 0, err
	}
	outDir := filepath.Join(tmpDir, "pages")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, 0, err
	}

	// Probe true total page count upfront via pure Go PDF reader so pdftoppm / mutool on Linux/Docker
	// never silently drop pages beyond maxPages without emitting the truncation notice.
	totalPages := probePDFPageCount(data)
	renderCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	switch renderer {
	case "pdftoppm":
		prefix := filepath.Join(outDir, "page")
		cmd := exec.CommandContext(renderCtx, "pdftoppm", "-png", "-r", "150", "-f", "1", "-l", strconv.Itoa(maxPages), pdfPath, prefix)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, 0, fmt.Errorf("pdftoppm 渲染失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	case "mutool":
		pattern := filepath.Join(outDir, "page-%04d.png")
		pageRange := fmt.Sprintf("1-%d", maxPages)
		cmd := exec.CommandContext(renderCtx, "mutool", "draw", "-r", "150", "-o", pattern, pdfPath, pageRange)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, 0, fmt.Errorf("mutool 渲染失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	case "macos_pdfkit":
		scriptPath := filepath.Join(tmpDir, "render.swift")
		swiftSrc := `import Foundation
import PDFKit
import AppKit

let args = CommandLine.arguments
guard args.count >= 4, let maxPages = Int(args[3]),
      let doc = PDFDocument(url: URL(fileURLWithPath: args[1])) else {
    fputs("failed to open pdf\n", stderr)
    exit(1)
}
print(doc.pageCount)
let limit = min(doc.pageCount, maxPages)
for idx in 0..<limit {
    guard let page = doc.page(at: idx) else { continue }
    let bounds = page.bounds(for: .mediaBox)
    let scale: CGFloat = 2.0
    let size = NSSize(width: max(1, bounds.width * scale), height: max(1, bounds.height * scale))
    let img = NSImage(size: size)
    img.lockFocus()
    NSColor.white.setFill()
    NSRect(origin: .zero, size: size).fill()
    if let ctx = NSGraphicsContext.current?.cgContext {
        ctx.scaleBy(x: scale, y: scale)
        page.draw(with: .mediaBox, to: ctx)
    }
    img.unlockFocus()
    guard let tiff = img.tiffRepresentation,
          let rep = NSBitmapImageRep(data: tiff),
          let png = rep.representation(using: .png, properties: [:]) else { continue }
    let outName = String(format: "page-%04d.png", idx + 1)
    try png.write(to: URL(fileURLWithPath: args[2]).appendingPathComponent(outName))
}
`
		if err := os.WriteFile(scriptPath, []byte(swiftSrc), 0o600); err != nil {
			return nil, 0, err
		}
		cmd := exec.CommandContext(renderCtx, "swift", scriptPath, pdfPath, outDir, strconv.Itoa(maxPages))
		out, err := cmd.CombinedOutput()
		if err != nil {
			return nil, 0, fmt.Errorf("macOS PDFKit 渲染失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		firstLine := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		if n, convErr := strconv.Atoi(firstLine); convErr == nil && n > 0 {
			totalPages = n
		}
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return nil, 0, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".png") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	pages := make([][]byte, 0, len(names))
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			return nil, 0, err
		}
		pages = append(pages, b)
	}
	if totalPages < len(pages) {
		totalPages = len(pages)
	}
	return pages, totalPages, nil
}

func probePDFPageCount(data []byte) (n int) {
	defer func() {
		if recover() != nil {
			n = 0
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0
	}
	return r.NumPage()
}
