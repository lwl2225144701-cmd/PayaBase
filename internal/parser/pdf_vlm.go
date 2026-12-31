package parser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const vlmPageSystemPrompt = `你是一个高精度文档版面解析引擎。请将输入的单页 PDF 图像准确还原为干净、结构化的 Markdown：
1. 严格按自然阅读顺序（正确处理双栏排版）逐字还原所有可见文字，严禁凭空编造未出现的内容。
2. 标题用 Markdown 级别（### / ####）还原；表格用标准 GFM Markdown 表格还原；数学公式用标准 LaTeX（$...$ 或 $$...$$）还原。
3. 如果页面包含架构图、曲线图、流程示意图或截图，请在对应位置输出简洁客观的图注块：> **[图示说明]** 描述图中的核心组件、坐标轴趋势或流程关系，便于后续全文检索。
4. 忽略页眉页脚装饰线；直接输出 Markdown 正文，不要加多余解释或外层代码块围栏。`

const (
	vlmMaxConcurrency  = 3
	vlmMaxEnrichImages = 12
)

const vlmImageCaptionPrompt = `用简洁客观的中文描述这张图片/架构图/图表的核心内容：1）图表主题与类型；2）所有关键模块、层级、数据与箭头流向关系；不要编造图中不存在的信息，控制在 180 字以内。`

var errVisionModelUnsupported = errors.New("vision unsupported by model")

type openAIVisionRequest struct {
	SystemPrompt       string
	UserPrompt         string
	ImageData          []byte
	ImageMIME          string
	SessionID          string
	MaxResponseBytes   int64
	UnsupportedMessage string // non-empty returns this formatted error instead of errVisionModelUnsupported
}

// callOpenAIVisionCompletion sends a single OpenAI-compatible multimodal /chat/completions
// request with a base64 image payload, handling OpenCode session headers, localhost proxy
// bypass, vision-unsupported 400/422 detection, and string/array choices decoding.
func callOpenAIVisionCompletion(ctx context.Context, cfg PDFParserConfig, vreq openAIVisionRequest) (string, error) {
	endpoint := cfg.Endpoint
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint = strings.TrimRight(endpoint, "/") + "/chat/completions"
	}

	mime := vreq.ImageMIME
	if mime == "" {
		mime = "image/png"
	}
	dataURI := fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(vreq.ImageData))

	messages := make([]map[string]any, 0, 2)
	if strings.TrimSpace(vreq.SystemPrompt) != "" {
		messages = append(messages, map[string]any{
			"role":    "system",
			"content": vreq.SystemPrompt,
		})
	}
	messages = append(messages, map[string]any{
		"role": "user",
		"content": []map[string]any{
			{"type": "text", "text": vreq.UserPrompt},
			{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
		},
	})

	rawBody, err := json.Marshal(map[string]any{
		"model":       cfg.ModelName,
		"temperature": 0.1,
		"messages":    messages,
	})
	if err != nil {
		return "", err
	}

	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", "PayaBase/2.0")
	if cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if isOpenCodeEndpoint(endpoint) && vreq.SessionID != "" {
		httpReq.Header.Set("x-opencode-session", vreq.SessionID)
	}

	client := newPDFHTTPClient(endpoint, timeout)
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	maxBytes := vreq.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if isVisionUnsupportedResponse(resp.StatusCode, msg) {
			if vreq.UnsupportedMessage != "" {
				return "", errors.New(vreq.UnsupportedMessage)
			}
			return "", errVisionModelUnsupported
		}
		if len(msg) > 220 {
			msg = msg[:220] + "..."
		}
		if msg == "" {
			return "", fmt.Errorf("HTTP %d", resp.StatusCode)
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
	return callOpenAIVisionCompletion(ctx, cfg, openAIVisionRequest{
		UserPrompt:       vlmImageCaptionPrompt,
		ImageData:        asset.Data,
		ImageMIME:        asset.MIMEType,
		SessionID:        fmt.Sprintf("ses_img_%d_%d", time.Now().UnixNano(), seq),
		MaxResponseBytes: 4 << 20,
	})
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
	return callOpenAIVisionCompletion(ctx, cfg, openAIVisionRequest{
		SystemPrompt:       vlmPageSystemPrompt,
		UserPrompt:         fmt.Sprintf("请将这第 %d/%d 页 PDF 图像转换为准确、完整的 Markdown。", pageNo, totalPages),
		ImageData:          pngBytes,
		ImageMIME:          "image/png",
		SessionID:          fmt.Sprintf("ses_pdf_%d_p%d", time.Now().UnixNano(), pageNo),
		MaxResponseBytes:   16 << 20,
		UnsupportedMessage: fmt.Sprintf("当前默认模型（%s）不支持识图，请在「模型与连接设置」切换支持视觉的多模态模型后重试", cfg.ModelName),
	})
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
