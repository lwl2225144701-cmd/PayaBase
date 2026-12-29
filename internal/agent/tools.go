package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"payabase/internal/db"
	"payabase/internal/llm"
)

const maxReadDocRunes = 16000

// ToolBox executes the 4 KB inspection tools against SQLite and stamps every
// returned evidence block with deduplicated [Sn] citation markers.
type ToolBox struct {
	store          *db.Store
	kbID           string
	registry       *CitationRegistry
	allowedDocIDs  []string
	allowedSet     map[string]struct{}
	accessedOrder  []string
	accessedTitles map[string]string
	totalFTSMS     int64
}

func NewToolBox(store *db.Store, kbID string, registry *CitationRegistry) *ToolBox {
	return &ToolBox{
		store:          store,
		kbID:           kbID,
		registry:       registry,
		accessedTitles: make(map[string]string),
	}
}

// WithDocIDs restricts all tool operations to the specified document IDs within the KB.
func (t *ToolBox) WithDocIDs(docIDs []string) *ToolBox {
	if len(docIDs) == 0 {
		t.allowedDocIDs = nil
		t.allowedSet = nil
		return t
	}
	allow := make(map[string]struct{}, len(docIDs))
	clean := make([]string, 0, len(docIDs))
	for _, id := range docIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := allow[id]; dup {
			continue
		}
		allow[id] = struct{}{}
		clean = append(clean, id)
	}
	t.allowedDocIDs = clean
	t.allowedSet = allow
	return t
}

func (t *ToolBox) isDocAllowed(docID string) bool {
	if len(t.allowedSet) == 0 {
		return true
	}
	_, ok := t.allowedSet[docID]
	return ok
}

func (t *ToolBox) recordAccess(docID, title string) {
	if docID == "" {
		return
	}
	if _, exists := t.accessedTitles[docID]; !exists {
		t.accessedOrder = append(t.accessedOrder, docID)
		t.accessedTitles[docID] = title
	}
}

// AccessedDocs returns the deduplicated list of document IDs and titles inspected during tool calls.
func (t *ToolBox) AccessedDocs() ([]string, []string) {
	if len(t.accessedOrder) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(t.accessedOrder))
	titles := make([]string, 0, len(t.accessedOrder))
	for _, id := range t.accessedOrder {
		ids = append(ids, id)
		titles = append(titles, t.accessedTitles[id])
	}
	return ids, titles
}

// FTSMS returns accumulated SQLite FTS5/section lookup duration in milliseconds.
func (t *ToolBox) FTSMS() int64 {
	return t.totalFTSMS
}

// Definitions returns the 4 surgical tools exposed to the LLM.
func (t *ToolBox) Definitions() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "list_documents",
			Description: "列出当前知识库中全部文档的 doc_id、标题、字数与章节目录，用于查看知识库全貌（目录已在系统提示中完整给出时无需重复调用）。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"keyword": map[string]any{
						"type":        "string",
						"description": "可选，按文档标题过滤关键词",
					},
				},
			},
		},
		{
			Name:        "search_kb",
			Description: "在当前知识库中进行中英文全文 BM25 检索，返回命中章节的编号、标题与片段（附带 [Sn] 引用编号）。支持指定 doc_id 在单篇文档内搜索。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "搜索关键词或短语（尽量提炼核心词，如“差旅住宿上限”或“v2.1 限流”）",
					},
					"doc_id": map[string]any{
						"type":        "string",
						"description": "可选，限定在指定 doc_id 文档内搜索",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "可选，返回条数上限（默认 8，最大 15）",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "read_section",
			Description: "读取指定文档某个自然章节的完整原文（包含完整表格与代码块），可设 window=1 同时读取前后相邻章节以补齐上下文。每节返回独立 [Sn] 引用编号。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"doc_id": map[string]any{
						"type":        "string",
						"description": "目标文档 ID",
					},
					"section_no": map[string]any{
						"type":        "integer",
						"description": "目标章节序号（从 1 开始）",
					},
					"window": map[string]any{
						"type":        "integer",
						"description": "可选，前后扩展章节数（默认 0，建议需要上下文时设 1，最大 2）",
					},
				},
				"required": []string{"doc_id", "section_no"},
			},
		},
		{
			Name:        "read_document",
			Description: "读取单篇较短文档的完整全文（按章节附带 [Sn] 引用编号）；若文档超长会按章节截断并提示后续章节号。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"doc_id": map[string]any{
						"type":        "string",
						"description": "目标文档 ID",
					},
				},
				"required": []string{"doc_id"},
			},
		},
	}
}

// Execute dispatches one tool call and returns (llmOutput, humanSummary, parsedArgs).
func (t *ToolBox) Execute(ctx context.Context, name, rawArgs string) (string, string, map[string]any) {
	parsedArgs := map[string]any{}
	if strings.TrimSpace(rawArgs) != "" {
		_ = json.Unmarshal([]byte(rawArgs), &parsedArgs)
	}

	switch name {
	case "list_documents":
		out, summary := t.execListDocuments(ctx, parsedArgs)
		return out, summary, parsedArgs
	case "search_kb":
		out, summary := t.execSearchKB(ctx, parsedArgs)
		return out, summary, parsedArgs
	case "read_section":
		out, summary := t.execReadSection(ctx, parsedArgs)
		return out, summary, parsedArgs
	case "read_document":
		out, summary := t.execReadDocument(ctx, parsedArgs)
		return out, summary, parsedArgs
	default:
		return fmt.Sprintf("错误：未知工具 %q，可用工具：list_documents / search_kb / read_section / read_document", name),
			"未知工具", parsedArgs
	}
}

func (t *ToolBox) execListDocuments(ctx context.Context, args map[string]any) (string, string) {
	start := time.Now()
	keyword := getStringArg(args, "keyword")
	docs, err := t.store.ListDocuments(ctx, t.kbID, keyword)
	t.totalFTSMS += time.Since(start).Milliseconds()
	if err != nil {
		return fmt.Sprintf("查询文档列表失败: %v", err), "查询失败"
	}
	docs = db.FilterDocsByIDs(docs, t.allowedDocIDs)
	if len(docs) == 0 {
		return "当前限定范围内没有匹配的文档。", "0 篇文档"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "共找到 %d 篇文档：\n", len(docs))
	for i, d := range docs {
		if i >= 60 {
			fmt.Fprintf(&b, "...其余 %d 篇已省略，请用 keyword 过滤或直接 search_kb。\n", len(docs)-i)
			break
		}
		headings := topLevelHeadings(d.Outline, 6)
		fmt.Fprintf(&b, "- doc_id=`%s` | 《%s》 | %d 字 | %d 节", d.ID, d.Title, d.CharCount, d.SectionCount)
		if len(headings) > 0 {
			b.WriteString(" | 目录：" + strings.Join(headings, " / "))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n"), fmt.Sprintf("列出 %d 篇文档", len(docs))
}

func (t *ToolBox) execSearchKB(ctx context.Context, args map[string]any) (string, string) {
	query := strings.TrimSpace(getStringArg(args, "query"))
	if query == "" {
		return "错误：search_kb 缺少 query 参数。", "参数缺失"
	}
	docID := strings.TrimSpace(getStringArg(args, "doc_id"))
	if docID != "" && !t.isDocAllowed(docID) {
		return fmt.Sprintf("文档 doc_id=%s 不在当前勾选的检索范围内。", docID), "超出范围"
	}
	limit := getIntArg(args, "limit", 8)
	if limit <= 0 {
		limit = 8
	}
	if limit > 15 {
		limit = 15
	}

	searchDocIDs := t.allowedDocIDs
	if docID != "" {
		searchDocIDs = []string{docID}
	}

	start := time.Now()
	hits, err := t.store.SearchSectionsScoped(ctx, t.kbID, searchDocIDs, query, limit)
	t.totalFTSMS += time.Since(start).Milliseconds()
	if err != nil {
		return fmt.Sprintf("全文检索失败: %v", err), "检索失败"
	}
	if len(hits) == 0 {
		return fmt.Sprintf("未检索到与 %q 相关的片段。请尝试换用更简短的核心关键词，或检查目录确认库中是否包含该主题。", query),
			fmt.Sprintf("检索 %q：0 命中", query)
	}

	var blocks []string
	for _, h := range hits {
		t.recordAccess(h.DocID, h.DocTitle)
		marker := t.registry.Register(
			h.DocID, h.DocTitle, h.SectionNo,
			h.Heading, h.StartLine, h.EndLine, h.Content,
		)
		header := FormatEvidenceHeader(marker, h.DocTitle, h.Heading)
		meta := fmt.Sprintf("(doc_id=%s, section_no=%d, 行 %d-%d)", h.DocID, h.SectionNo, h.StartLine, h.EndLine)
		blocks = append(blocks, fmt.Sprintf("%s %s\n%s", header, meta, h.Snippet))
	}
	return strings.Join(blocks, "\n\n---\n\n"), fmt.Sprintf("检索 %q：命中 %d 个章节", query, len(hits))
}

func (t *ToolBox) execReadSection(ctx context.Context, args map[string]any) (string, string) {
	docID := strings.TrimSpace(getStringArg(args, "doc_id"))
	secNo := getIntArg(args, "section_no", 0)
	window := getIntArg(args, "window", 0)
	if docID == "" || secNo < 1 {
		return "错误：read_section 需要有效的 doc_id 与 section_no（>=1）。", "参数缺失"
	}
	if !t.isDocAllowed(docID) {
		return fmt.Sprintf("文档 doc_id=%s 不在当前勾选的检索范围内。", docID), "超出范围"
	}
	if window > 2 {
		window = 2
	}
	if window < 0 {
		window = 0
	}

	start := time.Now()
	doc, err := t.store.GetDocument(ctx, t.kbID, docID, false)
	if err != nil {
		t.totalFTSMS += time.Since(start).Milliseconds()
		return fmt.Sprintf("未找到文档 doc_id=%s。", docID), "文档不存在"
	}

	sections, err := t.store.GetSectionWindow(ctx, doc.ID, secNo, window)
	t.totalFTSMS += time.Since(start).Milliseconds()
	if err != nil {
		return fmt.Sprintf("读取章节失败: %v", err), "读取失败"
	}
	if len(sections) == 0 {
		return fmt.Sprintf("文档《%s》不存在第 %d 节（总节数：%d）。", doc.Title, secNo, doc.SectionCount), "章节不存在"
	}

	t.recordAccess(doc.ID, doc.Title)

	// Register each returned section individually by (doc_id, section_no) to guarantee
	// unambiguous, deduplicated [Sn] citations even when window > 0.
	var blocks []string
	for _, sec := range sections {
		marker := t.registry.Register(
			doc.ID, doc.Title, sec.SectionNo,
			sec.Heading, sec.StartLine, sec.EndLine, sec.Content,
		)
		header := FormatEvidenceHeader(marker, doc.Title, sec.Heading)
		meta := fmt.Sprintf("(doc_id=%s, section_no=%d/%d, 行 %d-%d)", doc.ID, sec.SectionNo, doc.SectionCount, sec.StartLine, sec.EndLine)
		blocks = append(blocks, fmt.Sprintf("%s %s\n%s", header, meta, sec.Content))
	}
	return strings.Join(blocks, "\n\n---\n\n"), fmt.Sprintf("阅读《%s》第 %d 节（共 %d 节）", doc.Title, secNo, len(sections))
}

func (t *ToolBox) execReadDocument(ctx context.Context, args map[string]any) (string, string) {
	docID := strings.TrimSpace(getStringArg(args, "doc_id"))
	if docID == "" {
		return "错误：read_document 缺少 doc_id 参数。", "参数缺失"
	}
	if !t.isDocAllowed(docID) {
		return fmt.Sprintf("文档 doc_id=%s 不在当前勾选的检索范围内。", docID), "超出范围"
	}

	start := time.Now()
	doc, err := t.store.GetDocument(ctx, t.kbID, docID, false)
	if err != nil {
		t.totalFTSMS += time.Since(start).Milliseconds()
		return fmt.Sprintf("未找到文档 doc_id=%s。", docID), "文档不存在"
	}

	sections, err := t.store.GetSectionsByDoc(ctx, doc.ID)
	t.totalFTSMS += time.Since(start).Milliseconds()
	if err != nil {
		return fmt.Sprintf("读取文档内容失败: %v", err), "读取失败"
	}
	if len(sections) == 0 {
		return fmt.Sprintf("文档《%s》内容为空。", doc.Title), "文档为空"
	}

	t.recordAccess(doc.ID, doc.Title)

	var blocks []string
	totalRunes := 0
	truncatedAt := 0

	for _, sec := range sections {
		secRunes := utf8.RuneCountInString(sec.Content)
		if totalRunes > 0 && totalRunes+secRunes > maxReadDocRunes {
			truncatedAt = sec.SectionNo
			break
		}
		marker := t.registry.Register(
			doc.ID, doc.Title, sec.SectionNo,
			sec.Heading, sec.StartLine, sec.EndLine, sec.Content,
		)
		header := FormatEvidenceHeader(marker, doc.Title, sec.Heading)
		blocks = append(blocks, fmt.Sprintf("%s (section_no=%d/%d)\n%s", header, sec.SectionNo, doc.SectionCount, sec.Content))
		totalRunes += secRunes
	}

	out := strings.Join(blocks, "\n\n---\n\n")
	if truncatedAt > 0 {
		out += fmt.Sprintf("\n\n（文档较长，已截断至第 %d 节；如需继续阅读请调用 read_section(doc_id=%q, section_no=%d, window=1)）", truncatedAt-1, doc.ID, truncatedAt)
	}
	return out, fmt.Sprintf("阅读《%s》（%d 字）", doc.Title, totalRunes)
}

func getStringArg(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func getIntArg(args map[string]any, key string, fallback int) int {
	v, ok := args[key]
	if !ok || v == nil {
		return fallback
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return fallback
}
