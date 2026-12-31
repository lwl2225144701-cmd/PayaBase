package parser

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"payabase/internal/db"
)

var (
	ErrUnsupportedType = errors.New("不支持的文件类型，仅支持 md / txt / docx / pdf")
	ErrEmptyContent    = errors.New("未能从文档中提取到有效文本内容")
)

// ExtractedAsset holds a binary image/media asset extracted from a document (e.g. DOCX / PDF).
type ExtractedAsset struct {
	Filename     string
	MIMEType     string
	Data         []byte
	FallbackText string // Optional text extracted inside a cropped vector figure when VLM is absent
}

// ParseOptions configures optional parsing behaviors such as asset URL prefixing,
// PDF parser routing, and incremental progress callbacks.
type ParseOptions struct {
	Context        context.Context
	AssetURLPrefix string
	PDFParser      PDFParserConfig
	OnProgress     func(done, total int, stage string)
}

// ParsedDocument holds the normalized Markdown text, outline, natural sections, and extracted assets.
type ParsedDocument struct {
	FileType   string
	ContentMD  string
	CharCount  int
	Outline    []db.OutlineItem
	Sections   []db.DocSection
	Assets     []ExtractedAsset
	EngineUsed string
	AutoNote   string
}

// SupportedExt validates and normalizes a file extension (without leading dot).
func SupportedExt(filename string) (string, bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	switch ext {
	case "md", "markdown":
		return "md", true
	case "txt":
		return "txt", true
	case "docx":
		return "docx", true
	case "pdf":
		return "pdf", true
	default:
		return ext, false
	}
}

// BuildParsedMarkdownDocument parses in-memory Markdown text (e.g. imported from Feishu)
// through the exact same normalization, heading extraction, sectioning, and line-number
// alignment pipeline as local .md file uploads.
func BuildParsedMarkdownDocument(title, rawMarkdown string) (*ParsedDocument, error) {
	mdText := strings.TrimSpace(normalizeHTMLImages(normalizeText(rawMarkdown)))
	if mdText == "" {
		return nil, ErrEmptyContent
	}
	parsed, err := finalizeParsedMarkdown("md", mdText, nil, "", "")
	if err != nil {
		return nil, err
	}
	// If the Markdown had no headings at all and fell back to the generic "正文" heading,
	// enrich the single section/outline heading with the document title when available.
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle != "" && len(parsed.Sections) == 1 && parsed.Sections[0].Heading == "正文" {
		parsed.Sections[0].Heading = cleanTitle
		parsed.Outline[0].Heading = cleanTitle
	}
	return parsed, nil
}

// Parse extracts normalized Markdown/text and builds natural structural sections.
func Parse(filename string, data []byte) (*ParsedDocument, error) {
	return ParseWithOptions(filename, data, ParseOptions{})
}

// ParseWithOptions extracts normalized Markdown/text, embedded media assets, and structural sections.
func ParseWithOptions(filename string, data []byte, opts ParseOptions) (*ParsedDocument, error) {
	ext, ok := SupportedExt(filename)
	if !ok {
		return nil, fmt.Errorf("%w: .%s", ErrUnsupportedType, ext)
	}

	var mdText string
	var assets []ExtractedAsset
	var engineUsed string
	var autoNote string
	var err error

	switch ext {
	case "md":
		mdText = normalizeHTMLImages(normalizeText(string(data)))
	case "txt":
		mdText = normalizeText(string(data))
	case "docx":
		mdText, assets, err = extractDocxMarkdown(data, opts.AssetURLPrefix)
		if err != nil {
			return nil, err
		}
	case "pdf":
		mdText, assets, engineUsed, autoNote, err = extractPDFEnhanced(opts.Context, filename, data, opts.PDFParser, opts.AssetURLPrefix, opts.OnProgress)
		if err != nil {
			return nil, err
		}
	}

	mdText = strings.TrimSpace(mdText)
	if mdText == "" {
		if ext == "pdf" {
			return nil, fmt.Errorf("%w（可能是纯扫描图片 PDF，请先在「模型与连接设置」配置支持识图的默认模型后重试）", ErrEmptyContent)
		}
		return nil, ErrEmptyContent
	}

	return finalizeParsedMarkdown(ext, mdText, assets, engineUsed, autoNote)
}

func finalizeParsedMarkdown(
	fileType, mdText string,
	assets []ExtractedAsset,
	engineUsed, autoNote string,
) (*ParsedDocument, error) {
	sections := sectionizeMarkdown(mdText, defaultMaxSectionRunes)
	if len(sections) == 0 {
		return nil, ErrEmptyContent
	}

	outline := make([]db.OutlineItem, 0, len(sections))
	for _, s := range sections {
		outline = append(outline, db.OutlineItem{
			SectionNo: s.SectionNo,
			Heading:   s.Heading,
			Level:     s.Level,
			StartLine: s.StartLine,
			EndLine:   s.EndLine,
			CharCount: s.CharCount,
		})
	}

	return &ParsedDocument{
		FileType:   fileType,
		ContentMD:  mdText,
		CharCount:  utf8.RuneCountInString(mdText),
		Outline:    outline,
		Sections:   sections,
		Assets:     assets,
		EngineUsed: engineUsed,
		AutoNote:   autoNote,
	}, nil
}

func normalizeText(raw string) string {
	// Strip UTF-8 BOM if present.
	raw = strings.TrimPrefix(raw, "\uFEFF")
	// Replace invalid UTF-8 sequences cleanly.
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "")
	}
	// Normalize line endings.
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	// Strip NUL bytes that could confuse string handling.
	raw = strings.ReplaceAll(raw, "\x00", "")
	return raw
}
