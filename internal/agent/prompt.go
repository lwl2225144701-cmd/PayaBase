package agent

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	"payabase/internal/db"
)

const (
	fastPathMaxKBChars      = 8000
	fastPathMaxHistoryChars = 4000
	outlineDocThreshold     = 30
	outlineDocCap           = 20
	outlineMaxRunes         = 1800
)

const generalSystemPrompt = `你是 PayaBase 个人 AI 助手。当前未绑定知识库（或所选知识库暂无文档），请基于你的通用知识清晰、直接地回答用户问题；如需结合个人资料作答，可提醒用户先在知识库中上传文档。`

const kbSystemPromptTemplate = `你是 PayaBase 个人知识库助手。你的回答必须优先基于当前知识库中的原文证据，禁止编造库中不存在的事实、数字或条款。

## 当前知识库概况
- 知识库名称：{{.KBName}}
- 文档总数：{{.DocCount}} 篇（共约 {{.TotalChars}} 字）
- 轻量目录：
{{.OutlineSummary}}

## 检索与工具使用策略
1. **直接回答（Fast Path）**：如果当前问题与知识库无关（如闲聊、通用常识），或下方已直接注入全文且信息足够，直接回答，不要调用任何工具。
2. **先搜后读**：需要查证事实时，优先调用 ` + "`search_kb`" + ` 定位相关章节（可拆出核心关键词并行或精简查询）；不要在已有目录摘要的情况下盲目重复调用 ` + "`list_documents`" + `。
3. **完整读原文**：当 ` + "`search_kb`" + ` 返回的片段包含表格、代码块、跨句条件或上下文不完整时，必须调用 ` + "`read_section`" + `（可设 ` + "`window=1`" + `）读取完整章节后再作答；若目标文档字数较短，可直接调用 ` + "`read_document`" + `。
4. **控制轮数**：最多调用 5 轮工具。拿到足够证据后立刻停止检索并开始流式作答；如果检索 2 轮仍无相关结果，直接明确告知用户“当前知识库中未找到相关依据”。

## 引用规范（严格遵守）
- 每次工具返回的内容都会附带唯一引用编号（如 ` + "`[S1]`" + `、` + "`[S2]`" + `）。
- 在陈述具体事实、数据、规则、代码或表格结论时，必须在句末标注对应的引用角标，例如：` + "`差旅住宿上限为 500 元/晚[S1]。`" + `
- 同一事实对应多条证据时可合并标注，如 ` + "`[S1][S2]`" + `。
- **严禁**自行编造工具未返回的编号（例如工具只给了 ` + "`[S1]`" + `、` + "`[S2]`" + `，不得输出 ` + "`[S3]`" + `）。
- 如果不同章节说法冲突，如实列出两处原文结论并分别标注引用，不要自行替用户做主观取舍。

## 输出风格
- 调用工具前不要输出“我来检索…”“接下来我再查看…”等过程过渡独白，直接发起工具调用；拿到足够证据后直接从最终结论开始作答。
- 先给直接结论，再展开关键依据或细节。
- 涉及表格、步骤或参数对比时使用清晰的 Markdown 排版。
- 回答末尾不要输出“参考文献”列表（前端会根据角标自动渲染引用抽屉）。{{if .FullContent}}

## 全量文档内容
{{.FullContent}}{{end}}`

var parsedKBPromptTmpl = template.Must(template.New("kb_system_prompt").Parse(kbSystemPromptTemplate))

// PromptData carries template variables rendered into kbSystemPromptTemplate.
type PromptData struct {
	KBName         string
	DocCount       int
	TotalChars     int
	OutlineSummary string
	FullContent    string
}

// RenderKBSystemPrompt renders the PayaBase V2 KB system prompt.
func RenderKBSystemPrompt(data PromptData) (string, error) {
	var buf bytes.Buffer
	if err := parsedKBPromptTmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// ShouldUseFastPath decides whether a KB is small enough to inject directly with tools disabled.
func ShouldUseFastPath(totalChars, historyChars int) bool {
	return totalChars > 0 && totalChars < fastPathMaxKBChars && historyChars < fastPathMaxHistoryChars
}

// BuildOutlineSummary formats a compact KB table of contents kept within ~1K tokens:
// each doc lists doc_id, title, char count, and top-level headings.
// When > 30 docs exist, only the first 20 are listed with a remainder notice.
func BuildOutlineSummary(docs []db.Document) string {
	if len(docs) == 0 {
		return "（暂无文档）"
	}

	limit := len(docs)
	truncated := 0
	if len(docs) > outlineDocThreshold {
		limit = outlineDocCap
		truncated = len(docs) - limit
	}

	var b strings.Builder
	shown := 0
	for i := 0; i < limit; i++ {
		d := docs[i]
		headings := topLevelHeadings(d.Outline, 5)
		line := fmt.Sprintf("- `%s` 《%s》（%d 字）", d.ID, d.Title, d.CharCount)
		if len(headings) > 0 {
			line += "｜目录：" + strings.Join(headings, " / ")
		}
		line += "\n"

		if shown > 0 && len([]rune(b.String()))+len([]rune(line)) > outlineMaxRunes {
			truncated = len(docs) - shown
			break
		}
		b.WriteString(line)
		shown++
	}

	if truncated > 0 {
		fmt.Fprintf(&b, "（其余 %d 篇可通过 list_documents 查看）\n", truncated)
	}
	return strings.TrimRight(b.String(), "\n")
}

// BuildFastPathContent formats all sections of a small KB with registered [Sn] prefixes
// so Fast Path answers share the exact same verifiable citation mechanism as Tool Path.
func BuildFastPathContent(sections []db.FastPathSection, registry *CitationRegistry) string {
	var blocks []string
	for _, sec := range sections {
		marker := registry.Register(
			sec.DocID, sec.DocTitle, sec.SectionNo,
			sec.Heading, sec.StartLine, sec.EndLine, sec.Content,
		)
		header := FormatEvidenceHeader(marker, sec.DocTitle, sec.Heading)
		blocks = append(blocks, fmt.Sprintf("%s\n%s", header, strings.TrimSpace(sec.Content)))
	}
	return strings.Join(blocks, "\n\n---\n\n")
}

var reSyntheticPDFPageHeading = regexp.MustCompile(`^第\s*\d+\s*页$`)

func topLevelHeadings(outline []db.OutlineItem, maxCount int) []string {
	if len(outline) == 0 {
		return nil
	}

	extractSemanticTop := func(raw string) string {
		h := strings.TrimSpace(raw)
		if h == "" || h == "正文" {
			return ""
		}
		// Keep top-level segment before " > " to stay concise.
		// For legacy un-reparsed PDFs ("第 N 页 > 实际标题"), skip the synthetic page prefix.
		if top, rest, ok := strings.Cut(h, " > "); ok {
			top = strings.TrimSpace(top)
			if reSyntheticPDFPageHeading.MatchString(top) {
				rest = strings.TrimSpace(rest)
				if nextTop, _, hasMore := strings.Cut(rest, " > "); hasMore {
					h = strings.TrimSpace(nextTop)
				} else {
					h = rest
				}
			} else {
				h = top
			}
		}
		if h == "" || h == "正文" {
			return ""
		}
		return h
	}

	hasSemantic := false
	candidates := make([]string, 0, len(outline))
	for _, item := range outline {
		h := extractSemanticTop(item.Heading)
		if h == "" {
			continue
		}
		if !reSyntheticPDFPageHeading.MatchString(h) {
			hasSemantic = true
		}
		candidates = append(candidates, h)
	}

	var out []string
	seen := make(map[string]struct{})
	for _, h := range candidates {
		if hasSemantic && reSyntheticPDFPageHeading.MatchString(h) {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
		if len(out) >= maxCount {
			break
		}
	}
	return out
}
