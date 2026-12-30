package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"payabase/eval/trace"
	"payabase/internal/db"
	"payabase/internal/llm"
)

const (
	deliverableMaxEvidenceRunes = 18000
	deliverableMaxAutoDocs      = 8
	deliverableMaxPriorRunes    = 3500
)

// DeliverableRequest carries parameters for generating or refining a studio deliverable.
type DeliverableRequest struct {
	KBID        string
	Kind        db.DeliverableKind
	DocIDs      []string // optional subset; empty means all docs in KB (auto-scoped if large)
	Instruction string   // optional user refinement prompt from bottom @Scope capsule
	ModelCfg    llm.ModelConfig
	ModelLabel  string
}

// ==================== Structured Deliverable Schemas ====================

type ConflictMatrixPayload struct {
	Title   string              `json:"title"`
	Summary string              `json:"summary"`
	Columns []string            `json:"columns"`
	Rows    []ConflictMatrixRow `json:"rows"`
}

type ConflictMatrixRow struct {
	Topic  string   `json:"topic"`
	Values []string `json:"values"`
	Status string   `json:"status"` // conflict | aligned | gap
	Impact string   `json:"impact"`
}

type KeyRulesPayload struct {
	Title   string         `json:"title"`
	Summary string         `json:"summary"`
	Groups  []KeyRuleGroup `json:"groups"`
}

type KeyRuleGroup struct {
	Category string        `json:"category"`
	Rules    []KeyRuleItem `json:"rules"`
}

type KeyRuleItem struct {
	Rule      string `json:"rule"`
	Threshold string `json:"threshold"`
	Severity  string `json:"severity"` // must | recommended | exception
	Detail    string `json:"detail"`
	Exception string `json:"exception,omitempty"`
}

type OnePageBriefPayload struct {
	Title     string         `json:"title"`
	TLDR      string         `json:"tldr"`
	Metrics   []BriefMetric  `json:"metrics"`
	Sections  []BriefSection `json:"sections"`
	Risks     []string       `json:"risks"`
	NextSteps []string       `json:"next_steps"`
}

type BriefMetric struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Citation string `json:"citation,omitempty"`
}

type BriefSection struct {
	Heading string   `json:"heading"`
	Bullets []string `json:"bullets"`
}

type FlashcardsPayload struct {
	Title   string          `json:"title"`
	Summary string          `json:"summary"`
	Cards   []FlashcardItem `json:"cards"`
}

type FlashcardItem struct {
	Tag      string `json:"tag"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	KeyPoint string `json:"key_point,omitempty"`
}

// GenerateDeliverable collects verified SQLite FTS5 evidence, invokes the configured LLM
// to synthesize a structured deliverable (with automatic Markdown fallback for small models),
// persists the snapshot with source_signature, and returns the completed Deliverable.
func (r *Runner) GenerateDeliverable(
	ctx context.Context,
	req DeliverableRequest,
	emit EmitFunc,
) (out *db.Deliverable, retErr error) {
	if emit == nil {
		emit = func(Event) error { return nil }
	}

	totalStart := time.Now()
	modelLabel := strings.TrimSpace(req.ModelLabel)
	if modelLabel == "" {
		modelLabel = req.ModelCfg.ModelName
	}
	tr := &trace.Trace{
		ID:         trace.NewID(),
		Kind:       trace.KindDeliverable,
		KBID:       req.KBID,
		Label:      string(req.Kind),
		ModelLabel: modelLabel,
		Status:     trace.StatusOK,
		Spans:      trace.NewSpans(),
		CreatedAt:  time.Now().UTC(),
	}
	var (
		scopeMS, ftsMS, readMS, llmMS, ttftMS, citeMS int64
		citationCount, hallucinatedCount              int
		llmCalls, inputTokens, outputTokens           int
		totalTokens                                   int
		usageReported, fastFull                       bool
		usedCitations                                 []db.Citation
	)
	registry := NewCitationRegistry()
	defer func() {
		tr.TotalMS = time.Since(totalStart).Milliseconds()
		tr.TTFTMS = ttftMS
		tr.LLMCalls = llmCalls
		tr.InputTokens = inputTokens
		tr.OutputTokens = outputTokens
		tr.TotalTokens = totalTokens
		tr.UsageReported = usageReported
		tr.CitationCount = citationCount
		tr.HallucinatedCitationCount = hallucinatedCount
		tr.FastPath = fastFull
		tr.Evidence = toTraceCitations(registry.All())
		tr.Citations = toTraceCitations(usedCitations)
		trace.SetSpan(tr.Spans, trace.SpanScope, scopeMS, trace.SpanStatusOK, "")
		if fastFull {
			trace.SetSpan(tr.Spans, trace.SpanFTS, 0, trace.SpanStatusSkipped, "Fast Path 未使用全文检索")
		} else {
			trace.SetSpan(tr.Spans, trace.SpanFTS, ftsMS, trace.SpanStatusOK, "")
		}
		trace.SetSpan(tr.Spans, trace.SpanRead, readMS, trace.SpanStatusOK, "")
		trace.SetSpan(tr.Spans, trace.SpanLLM, llmMS, trace.SpanStatusOK, fmt.Sprintf("%d 次模型调用，首字 %dms", llmCalls, ttftMS))
		trace.SetSpan(tr.Spans, trace.SpanCiteCheck, citeMS, trace.SpanStatusOK, "")
		if retErr != nil {
			if errors.Is(retErr, context.Canceled) {
				tr.Status = trace.StatusCanceled
			} else {
				tr.Status = trace.StatusError
			}
			tr.ErrorMessage = retErr.Error()
		}
		saveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := r.traces.Insert(saveCtx, tr); err != nil {
			log.Printf("trace: save deliverable trace failed: %v", err)
		}
		cancel()
	}()
	if !db.IsValidDeliverableKind(string(req.Kind)) {
		return nil, fmt.Errorf("不支持的成品类型: %s", req.Kind)
	}
	kb, err := r.store.GetKB(ctx, req.KBID)
	if err != nil {
		return nil, err
	}

	allDocs, err := r.store.ListDocuments(ctx, kb.ID, "")
	if err != nil {
		return nil, fmt.Errorf("load kb documents: %w", err)
	}
	if len(allDocs) == 0 {
		return nil, errors.New("当前知识库还没有文档，请先上传资料")
	}

	explicitScope := len(req.DocIDs) > 0
	scopeDocs := db.FilterDocsByIDs(allDocs, req.DocIDs)
	if len(scopeDocs) == 0 {
		return nil, errors.New("当前勾选的文档范围为空，请在 Sources 抽屉中至少选择一篇文档")
	}

	// Deterministic fingerprint over the active source scope so any add/delete/re-scope marks stale.
	sourceSig := db.ComputeSourceSignature(scopeDocs)
	scopeMS = time.Since(totalStart).Milliseconds()

	ftsStart := time.Now()
	evidence, usedDocIDs, usedDocTitles, fastFull, gatherFTSMS, gatherReadMS, err := r.gatherDeliverableEvidence(
		ctx, kb.ID, req.Kind, req.Instruction, scopeDocs, explicitScope, registry,
	)
	if err != nil {
		return nil, err
	}
	evidenceMS := time.Since(ftsStart).Milliseconds()
	// ftsMS/readMS feed the trace spans; ScopeMeta keeps the combined gather
	// time for backwards compatibility with the existing UI.
	ftsMS = gatherFTSMS
	readMS = gatherReadMS

	scopeMeta := &db.ScopeMeta{
		ScopedDocs:      len(usedDocIDs),
		TotalDocs:       len(allDocs),
		ScopedDocIDs:    usedDocIDs,
		ScopedDocTitles: usedDocTitles,
		FTSMS:           evidenceMS,
		FastPath:        fastFull,
	}
	_ = emit(Event{Type: "scope", Data: scopeMeta})

	// If refining an existing deliverable via bottom @Scope capsule, include compact prior summary.
	priorMarkdown := ""
	instruction := strings.TrimSpace(req.Instruction)
	if instruction != "" {
		if existing, err := r.store.GetDeliverable(ctx, kb.ID, req.Kind); err == nil && existing != nil {
			priorMarkdown = trimRunes(existing.MarkdownText, deliverableMaxPriorRunes)
		}
	}

	sysPrompt, userPrompt := buildDeliverablePrompts(
		kb.Name, req.Kind, usedDocTitles, evidence, instruction, priorMarkdown,
	)

	messages := []llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userPrompt},
	}

	var rawBuf strings.Builder
	lastEmit := time.Now()
	llmStart := time.Now()
	llmCalls = 1
	res, err := r.llmClient.ChatStream(ctx, req.ModelCfg, messages, nil, func(delta string) error {
		if delta == "" {
			return nil
		}
		rawBuf.WriteString(delta)
		if time.Since(lastEmit) >= 180*time.Millisecond {
			lastEmit = time.Now()
			_ = emit(Event{
				Type: "progress",
				Data: map[string]any{
					"chars": utf8.RuneCountInString(rawBuf.String()),
				},
			})
		}
		return nil
	})
	llmMS = time.Since(llmStart).Milliseconds()
	if err != nil {
		return nil, err
	}
	if res != nil {
		ttftMS = res.TTFTMS
		usageReported = res.Usage.Reported
		if res.Usage.Reported {
			inputTokens = res.Usage.PromptTokens
			outputTokens = res.Usage.CompletionTokens
			totalTokens = res.Usage.TotalTokens
			if totalTokens == 0 {
				totalTokens = inputTokens + outputTokens
			}
		}
	}

	rawText := strings.TrimSpace(rawBuf.String())
	if rawText == "" && res != nil {
		rawText = strings.TrimSpace(res.Content)
	}
	if rawText == "" {
		return nil, errors.New("模型返回内容为空，请重试或切换模型")
	}

	title, format, contentJSON, markdownText := parseAndFinalizeDeliverable(
		req.Kind, kb.Name, rawText, usedDocTitles,
	)

	// Extract verified citations referenced in structured payload or fallback markdown.
	citationScanText := markdownText
	if len(contentJSON) > 0 {
		citationScanText = string(contentJSON) + "\n" + markdownText
	}
	citeStart := time.Now()
	citations := registry.ExtractUsed(citationScanText)
	usedCitations = citations
	hallucinatedCount = registry.CountUnregistered(citationScanText)
	citationCount = len(citations)
	citeMS = time.Since(citeStart).Milliseconds()

	// Append clean reference footer to exportable Markdown (used by Export .md, not UI tables).
	exportMD := appendProvenanceFooter(markdownText, citations)

	// Store explicit doc IDs if user selected a subset; otherwise store the actual used doc IDs.
	persistedScopedIDs := usedDocIDs
	if explicitScope {
		persistedScopedIDs = make([]string, 0, len(scopeDocs))
		for _, d := range scopeDocs {
			persistedScopedIDs = append(persistedScopedIDs, d.ID)
		}
	}

	deliverable := &db.Deliverable{
		ID:              uuid.NewString(),
		KBID:            kb.ID,
		Kind:            req.Kind,
		Title:           title,
		Format:          format,
		Content:         contentJSON,
		MarkdownText:    exportMD,
		Citations:       citations,
		ScopedDocIDs:    persistedScopedIDs,
		ScopedDocCount:  len(usedDocIDs),
		TotalDocCount:   len(allDocs),
		SourceSignature: sourceSig,
		IsStale:         false,
		FTSMS:           evidenceMS,
		LatencyMS:       time.Since(totalStart).Milliseconds(),
		ModelLabel:      req.ModelLabel,
		Instruction:     instruction,
	}

	if err := r.store.UpsertDeliverable(ctx, deliverable); err != nil {
		return nil, fmt.Errorf("save deliverable snapshot: %w", err)
	}

	return deliverable, nil
}

// gatherDeliverableEvidence selects grounded sections using either full load (for small/medium scopes)
// or multi-probe SQLite FTS5 BM25 retrieval (for large KBs) within a bounded rune budget.
func (r *Runner) gatherDeliverableEvidence(
	ctx context.Context,
	kbID string,
	kind db.DeliverableKind,
	instruction string,
	scopeDocs []db.Document,
	explicitScope bool,
	registry *CitationRegistry,
) (evidence string, usedDocIDs []string, usedDocTitles []string, fastFull bool, ftsMS int64, readMS int64, err error) {
	gatherStart := time.Now()
	totalChars := 0
	docIDList := make([]string, 0, len(scopeDocs))
	docByID := make(map[string]db.Document, len(scopeDocs))
	for _, d := range scopeDocs {
		totalChars += d.CharCount
		docIDList = append(docIDList, d.ID)
		docByID[d.ID] = d
	}

	var chosen []db.FastPathSection

	if totalChars <= deliverableMaxEvidenceRunes && len(scopeDocs) <= 10 {
		var filterIDs []string
		if explicitScope {
			filterIDs = docIDList
		}
		sections, loadErr := r.store.GetKBSectionsForFastPathScoped(ctx, kbID, filterIDs)
		if loadErr != nil {
			return "", nil, nil, false, 0, 0, fmt.Errorf("load scoped sections: %w", loadErr)
		}
		chosen = sections
		fastFull = true
	} else {
		// Large KB or large scope: use SQLite FTS5 probes to pick the highest-signal sections
		// balanced across up to deliverableMaxAutoDocs documents.
		probes := buildDeliverableProbes(kind, instruction)
		var filterIDs []string
		if explicitScope {
			filterIDs = docIDList
		}

		type sectionKey struct {
			docID string
			secNo int
		}
		seenSec := make(map[sectionKey]struct{})
		docScore := make(map[string]float64)
		docHits := make(map[string][]db.FastPathSection)

		for _, q := range probes {
			searchStart := time.Now()
			hits, searchErr := r.store.SearchSectionsScoped(ctx, kbID, filterIDs, q, 12)
			ftsMS += time.Since(searchStart).Milliseconds()
			if searchErr != nil {
				continue
			}
			for _, h := range hits {
				k := sectionKey{docID: h.DocID, secNo: h.SectionNo}
				if _, dup := seenSec[k]; dup {
					continue
				}
				seenSec[k] = struct{}{}
				docScore[h.DocID] += h.Score + 1.0
				docHits[h.DocID] = append(docHits[h.DocID], db.FastPathSection{
					DocID:     h.DocID,
					DocTitle:  h.DocTitle,
					SectionNo: h.SectionNo,
					Heading:   h.Heading,
					StartLine: h.StartLine,
					EndLine:   h.EndLine,
					Content:   h.Content,
				})
			}
		}

		// Rank candidate docs by BM25 hit density.
		type rankedDoc struct {
			id    string
			score float64
		}
		ranked := make([]rankedDoc, 0, len(scopeDocs))
		for _, d := range scopeDocs {
			ranked = append(ranked, rankedDoc{id: d.ID, score: docScore[d.ID]})
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			return ranked[i].score > ranked[j].score
		})

		maxDocs := deliverableMaxAutoDocs
		if explicitScope && len(scopeDocs) < maxDocs {
			maxDocs = len(scopeDocs)
		}
		if len(ranked) > maxDocs {
			ranked = ranked[:maxDocs]
		}

		// Ensure each selected doc has at least its opening sections if FTS didn't hit it.
		for _, rd := range ranked {
			if len(docHits[rd.id]) == 0 {
				secs, secErr := r.store.GetSectionWindow(ctx, rd.id, 1, 2)
				if secErr == nil {
					title := docByID[rd.id].Title
					for _, s := range secs {
						docHits[rd.id] = append(docHits[rd.id], db.FastPathSection{
							DocID:     s.DocID,
							DocTitle:  title,
							SectionNo: s.SectionNo,
							Heading:   s.Heading,
							StartLine: s.StartLine,
							EndLine:   s.EndLine,
							Content:   s.Content,
						})
					}
				}
			}
		}

		// Round-robin assemble sections across selected docs up to deliverableMaxEvidenceRunes.
		usedRunes := 0
		for round := 0; round < 12 && usedRunes < deliverableMaxEvidenceRunes; round++ {
			added := false
			for _, rd := range ranked {
				list := docHits[rd.id]
				if round >= len(list) {
					continue
				}
				sec := list[round]
				secRunes := utf8.RuneCountInString(sec.Content)
				if usedRunes > 0 && usedRunes+secRunes > deliverableMaxEvidenceRunes {
					// Truncate oversized single section so the doc still participates.
					remain := deliverableMaxEvidenceRunes - usedRunes
					if remain < 400 {
						continue
					}
					sec.Content = trimRunes(sec.Content, remain)
					secRunes = utf8.RuneCountInString(sec.Content)
				}
				chosen = append(chosen, sec)
				usedRunes += secRunes
				added = true
				if usedRunes >= deliverableMaxEvidenceRunes {
					break
				}
			}
			if !added {
				break
			}
		}
	}

	if len(chosen) == 0 {
		return "", nil, nil, false, 0, 0, errors.New("未能在选定文档中提取到可用章节内容")
	}

	// Keep sections ordered by doc then section_no for clean LLM comprehension.
	docOrder := make(map[string]int, len(scopeDocs))
	for i, d := range scopeDocs {
		docOrder[d.ID] = i
	}
	sort.SliceStable(chosen, func(i, j int) bool {
		if chosen[i].DocID != chosen[j].DocID {
			return docOrder[chosen[i].DocID] < docOrder[chosen[j].DocID]
		}
		return chosen[i].SectionNo < chosen[j].SectionNo
	})

	var blocks []string
	seenDoc := make(map[string]struct{})
	for _, sec := range chosen {
		if _, ok := seenDoc[sec.DocID]; !ok {
			seenDoc[sec.DocID] = struct{}{}
			usedDocIDs = append(usedDocIDs, sec.DocID)
			usedDocTitles = append(usedDocTitles, sec.DocTitle)
		}
		marker := registry.Register(
			sec.DocID, sec.DocTitle, sec.SectionNo,
			sec.Heading, sec.StartLine, sec.EndLine, sec.Content,
		)
		header := FormatEvidenceHeader(marker, sec.DocTitle, sec.Heading)
		meta := fmt.Sprintf("(§%d · L%d-%d)", sec.SectionNo, sec.StartLine, sec.EndLine)
		blocks = append(blocks, fmt.Sprintf("%s %s\n%s", header, meta, strings.TrimSpace(sec.Content)))
	}

	totalMS := time.Since(gatherStart).Milliseconds()
	if ftsMS > totalMS {
		ftsMS = totalMS
	}
	readMS = totalMS - ftsMS
	return strings.Join(blocks, "\n\n---\n\n"), usedDocIDs, usedDocTitles, fastFull, ftsMS, readMS, nil
}

func buildDeliverableProbes(kind db.DeliverableKind, instruction string) []string {
	var probes []string
	if q := strings.TrimSpace(instruction); q != "" {
		probes = append(probes, q)
	}
	switch kind {
	case db.DeliverableConflictMatrix:
		probes = append(probes,
			"标准 上限 指标 要求 周期 限制 费用 审批",
			"SLA QPS timeout limit retention encryption RTO standard requirement",
			"规定 条款 版本 差异 兼容  SLA",
		)
	case db.DeliverableKeyRules:
		probes = append(probes,
			"必须 禁止 上限 审批 规则 红线 豁免 标准",
			"must required limit threshold policy exception penalty",
		)
	case db.DeliverableOnePageBrief:
		probes = append(probes,
			"概述 目标 架构 范围 核心 结论 风险 方案",
			"overview summary architecture goal scope risk milestone",
		)
	case db.DeliverableFlashcards:
		probes = append(probes,
			"定义 流程 规则 标准 条件 注意 区别",
			"definition rule process checklist requirement limit",
		)
	}
	return probes
}

func buildDeliverablePrompts(
	kbName string,
	kind db.DeliverableKind,
	docTitles []string,
	evidence string,
	instruction string,
	priorMarkdown string,
) (string, string) {
	commonRules := `你是 PayaBase 知识工作台的精密分析引擎。你必须严格基于下方带唯一引用编号（如 [S1]、[S2]）的原文证据生成结果：
1. 严禁编造原文中不存在的数字、条款、日期或结论；信息未提及处请如实注明“未提及”或标为 gap。
2. 每条具体事实、数值或规则必须在对应文本内标注准确的 [Sn] 角标（仅可使用下方出现的编号，严禁编造未出现的编号）。
3. 必须严格输出一个合法的 JSON 对象（不要用 Markdown 代码块包裹以外的多余说明文字，不要在 JSON 外输出任何解释）。
4. 语言与原文主语言保持一致（中文资料用简体中文输出，英文资料可保留专业术语或英文）。`

	var schemaSpec string
	switch kind {
	case db.DeliverableConflictMatrix:
		schemaSpec = `请生成「Cross-Document Conflict Matrix（跨文档冲突与口径比对矩阵）」，对比各文档在关键指标、参数、期限、条款与责任上的一致性、冲突点与缺口。
输出 JSON 结构如下：
{
  "title": "Cross-Document Conflict Matrix",
  "summary": "一句话总结核心冲突与覆盖情况",
  "columns": ["文档A名称", "文档B名称"],
  "rows": [
    {
      "topic": "比对主题/指标项（简洁明确）",
      "values": ["文档A中的原文要求与数值 [S1]", "文档B中的原文要求与数值 [S2]（未提及则写“未明确提及”）"],
      "status": "conflict | aligned | gap",
      "impact": "一句话说明差异影响或一致性结论"
    }
  ]
}
要求：
- columns 列出 2~4 份最具对比价值的文档名（若仅有 1 份文档，可按不同章节/角色作为列进行内部一致性核查）。
- 每行 values 长度必须严格等于 columns 长度。
- status 只能是 "conflict"（存在数值/口径矛盾）、"aligned"（一致）或 "gap"（一方有要求而另一方缺失约束）。
- 优先把 conflict 和 gap 排在前面，总行数控制在 4~12 行，聚焦高价值条款。`

	case db.DeliverableKeyRules:
		schemaSpec = `请生成「Key Rules（核心规则速查表）」，提炼硬性指标、阈值、流程红线与豁免例外条款，便于一线人员 10 秒查清边界。
输出 JSON 结构如下：
{
  "title": "核心规则速查表",
  "summary": "一句话概括规则覆盖范围",
  "groups": [
    {
      "category": "规则分组名（如：费用与审批红线 / SLA 与性能基线）",
      "rules": [
        {
          "rule": "规则名称",
          "threshold": "核心数值/红线（如：≤ 500 元/晚、≥ 800 QPS、出行前审批）",
          "severity": "must | recommended | exception",
          "detail": "具体约束说明并附精确引用 [S1]",
          "exception": "豁免条件或例外说明（无则留空字符串）"
        }
      ]
    }
  ]
}
要求：
- 分 2~5 个逻辑清晰的分组，共提炼 6~15 条最硬核、可执行的规则。
- severity 只能是 "must"（硬性红线）、"recommended"（建议标准）或 "exception"（豁免/例外）。`

	case db.DeliverableOnePageBrief:
		schemaSpec = `请生成「One-Page Brief（一页纸综述）」，将多份资料浓缩为可直接用于评审或汇报的高密度结构化简报。
输出 JSON 结构如下：
{
  "title": "一页纸综述",
  "tldr": "2~3 句话给出最高层面的核心结论与关键发现 [S1][S2]",
  "metrics": [
    { "label": "关键指标名", "value": "精确数值或结论", "citation": "[S1]" }
  ],
  "sections": [
    {
      "heading": "板块标题（如：核心要求与范围 / 关键机制与架构）",
      "bullets": [
        "高度凝练的要点（含关键数据与引用 [S1]）"
      ]
    }
  ],
  "risks": [
    "主要风险、矛盾点或待决问题 [S2]"
  ],
  "next_steps": [
    "具体可落地的下一步建议动作 [S1]"
  ]
}
要求：metrics 放 3~4 个最具代表性的核心数字/事实；sections 放 3~4 个板块，每板块 2~4 条精炼要点。`

	case db.DeliverableFlashcards:
		schemaSpec = `请生成「Flashcards（复盘与核查闪卡）」，用于规范培训、上线前逐项核查或快速复盘关键知识点。
输出 JSON 结构如下：
{
  "title": "复盘与核查闪卡",
  "summary": "一句话说明本组闪卡的核查重点",
  "cards": [
    {
      "tag": "所属主题标签（如：住宿标准 / 容灾 RTO）",
      "question": "直击要害的核查或提问（含具体边界场景）",
      "answer": "基于原文的精确解答并标注引用 [S1]",
      "key_point": "一句话速记结论（15~30 字）"
    }
  ]
}
要求：生成 6~10 张高质量闪卡，优先覆盖易混淆数值、红线条件、例外条款与文档差异点。`
	}

	sysPrompt := commonRules + "\n\n" + schemaSpec

	var userB strings.Builder
	fmt.Fprintf(&userB, "## 目标知识库：%s\n", kbName)
	fmt.Fprintf(&userB, "## 参与文档（共 %d 篇）：%s\n\n", len(docTitles), strings.Join(docTitles, "、"))
	if instruction != "" {
		fmt.Fprintf(&userB, "## 用户微调/聚焦指令\n%s\n\n", instruction)
		if priorMarkdown != "" {
			fmt.Fprintf(&userB, "## 上一版成品参考（请结合下方原文证据按用户指令更新）\n%s\n\n", priorMarkdown)
		}
	}
	fmt.Fprintf(&userB, "## 原文证据（请严格基于以下内容并引用 [Sn]）\n%s\n", evidence)

	return sysPrompt, userB.String()
}

var thinkTagRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

func stripThinkingAndFences(raw string) string {
	s := strings.TrimSpace(thinkTagRe.ReplaceAllString(raw, ""))
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if idx := strings.LastIndex(s, "```"); idx >= 0 {
			s = s[:idx]
		}
	}
	return strings.TrimSpace(s)
}

func extractJSONObject(raw string) string {
	cleaned := stripThinkingAndFences(raw)
	start := strings.IndexByte(cleaned, '{')
	end := strings.LastIndexByte(cleaned, '}')
	if start >= 0 && end > start {
		return strings.TrimSpace(cleaned[start : end+1])
	}
	return ""
}

func defaultTitleForKind(kind db.DeliverableKind) string {
	switch kind {
	case db.DeliverableConflictMatrix:
		return "Cross-Document Conflict Matrix"
	case db.DeliverableKeyRules:
		return "Key Rules · 核心规则速查"
	case db.DeliverableOnePageBrief:
		return "One-Page Brief · 一页纸综述"
	case db.DeliverableFlashcards:
		return "Flashcards · 核查闪卡"
	default:
		return "Deliverable"
	}
}

// parseAndFinalizeDeliverable parses structured JSON output and renders canonical exportable Markdown.
// If the model returns malformed JSON (e.g., smaller local models), it gracefully degrades to
// format="markdown" while preserving all [Sn] citations.
func parseAndFinalizeDeliverable(
	kind db.DeliverableKind,
	kbName string,
	rawText string,
	docTitles []string,
) (title string, format string, contentJSON json.RawMessage, markdownText string) {
	jsonCandidate := extractJSONObject(rawText)
	fallbackMD := stripThinkingAndFences(rawText)
	if fallbackMD == "" {
		fallbackMD = rawText
	}
	defaultTitle := defaultTitleForKind(kind)

	if jsonCandidate == "" {
		return defaultTitle, "markdown", nil, fallbackMD
	}

	switch kind {
	case db.DeliverableConflictMatrix:
		var p ConflictMatrixPayload
		if err := json.Unmarshal([]byte(jsonCandidate), &p); err == nil && len(p.Rows) > 0 {
			if strings.TrimSpace(p.Title) == "" {
				p.Title = defaultTitle
			}
			if len(p.Columns) == 0 {
				if len(docTitles) >= 2 {
					p.Columns = docTitles[:min(len(docTitles), 3)]
				} else {
					p.Columns = []string{"来源 A", "来源 B"}
				}
			}
			colCount := len(p.Columns)
			for i := range p.Rows {
				p.Rows[i].Status = normalizeMatrixStatus(p.Rows[i].Status)
				for len(p.Rows[i].Values) < colCount {
					p.Rows[i].Values = append(p.Rows[i].Values, "—")
				}
				if len(p.Rows[i].Values) > colCount {
					p.Rows[i].Values = p.Rows[i].Values[:colCount]
				}
			}
			canonical, _ := json.Marshal(p)
			return p.Title, "json", canonical, renderConflictMatrixMD(kbName, p)
		}

	case db.DeliverableKeyRules:
		var p KeyRulesPayload
		if err := json.Unmarshal([]byte(jsonCandidate), &p); err == nil && hasAnyRules(p.Groups) {
			if strings.TrimSpace(p.Title) == "" {
				p.Title = defaultTitle
			}
			for gi := range p.Groups {
				for ri := range p.Groups[gi].Rules {
					p.Groups[gi].Rules[ri].Severity = normalizeRuleSeverity(p.Groups[gi].Rules[ri].Severity)
				}
			}
			canonical, _ := json.Marshal(p)
			return p.Title, "json", canonical, renderKeyRulesMD(kbName, p)
		}

	case db.DeliverableOnePageBrief:
		var p OnePageBriefPayload
		if err := json.Unmarshal([]byte(jsonCandidate), &p); err == nil && (strings.TrimSpace(p.TLDR) != "" || len(p.Sections) > 0) {
			if strings.TrimSpace(p.Title) == "" {
				p.Title = defaultTitle
			}
			if p.Metrics == nil {
				p.Metrics = []BriefMetric{}
			}
			if p.Sections == nil {
				p.Sections = []BriefSection{}
			}
			if p.Risks == nil {
				p.Risks = []string{}
			}
			if p.NextSteps == nil {
				p.NextSteps = []string{}
			}
			canonical, _ := json.Marshal(p)
			return p.Title, "json", canonical, renderOnePageBriefMD(kbName, p)
		}

	case db.DeliverableFlashcards:
		var p FlashcardsPayload
		if err := json.Unmarshal([]byte(jsonCandidate), &p); err == nil && len(p.Cards) > 0 {
			if strings.TrimSpace(p.Title) == "" {
				p.Title = defaultTitle
			}
			canonical, _ := json.Marshal(p)
			return p.Title, "json", canonical, renderFlashcardsMD(kbName, p)
		}
	}

	// Graceful fallback: render raw text as Markdown with verified [Sn] citations intact.
	return defaultTitle, "markdown", nil, fallbackMD
}

func normalizeMatrixStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "conflict", "mismatch", "冲突", "不一致":
		return "conflict"
	case "aligned", "consistent", "match", "一致":
		return "aligned"
	case "gap", "missing", "缺口", "缺失":
		return "gap"
	default:
		return "gap"
	}
}

func normalizeRuleSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "must", "critical", "mandatory", "红线", "硬性", "必须":
		return "must"
	case "exception", "exempt", "豁免", "例外":
		return "exception"
	default:
		return "recommended"
	}
}

func hasAnyRules(groups []KeyRuleGroup) bool {
	for _, g := range groups {
		if len(g.Rules) > 0 {
			return true
		}
	}
	return false
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.TrimSpace(s)
}

func renderConflictMatrixMD(kbName string, p ConflictMatrixPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Title)
	fmt.Fprintf(&b, "> Knowledge Base: %s\n\n", kbName)
	if strings.TrimSpace(p.Summary) != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(p.Summary))
	}

	headers := append([]string{"Topic / Requirement"}, p.Columns...)
	headers = append(headers, "Status", "Impact")
	b.WriteString("| " + strings.Join(headers, " | ") + " |\n")
	seps := make([]string, len(headers))
	for i := range seps {
		seps[i] = "---"
	}
	b.WriteString("| " + strings.Join(seps, " | ") + " |\n")

	for _, row := range p.Rows {
		cells := make([]string, 0, len(headers))
		cells = append(cells, escapeMDCell(row.Topic))
		for _, v := range row.Values {
			cells = append(cells, escapeMDCell(v))
		}
		cells = append(cells, strings.ToUpper(row.Status), escapeMDCell(row.Impact))
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	return b.String()
}

func renderKeyRulesMD(kbName string, p KeyRulesPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Title)
	fmt.Fprintf(&b, "> Knowledge Base: %s\n\n", kbName)
	if strings.TrimSpace(p.Summary) != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(p.Summary))
	}
	for _, g := range p.Groups {
		fmt.Fprintf(&b, "## %s\n\n", g.Category)
		b.WriteString("| Rule | Threshold | Level | Detail | Exception |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, r := range g.Rules {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
				escapeMDCell(r.Rule),
				escapeMDCell(r.Threshold),
				strings.ToUpper(r.Severity),
				escapeMDCell(r.Detail),
				escapeMDCell(r.Exception),
			)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func renderOnePageBriefMD(kbName string, p OnePageBriefPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Title)
	fmt.Fprintf(&b, "> Knowledge Base: %s\n\n", kbName)
	if strings.TrimSpace(p.TLDR) != "" {
		fmt.Fprintf(&b, "## TL;DR\n\n%s\n\n", strings.TrimSpace(p.TLDR))
	}
	if len(p.Metrics) > 0 {
		b.WriteString("## Key Metrics\n\n")
		for _, m := range p.Metrics {
			fmt.Fprintf(&b, "- **%s**: %s %s\n", m.Label, m.Value, strings.TrimSpace(m.Citation))
		}
		b.WriteString("\n")
	}
	for _, sec := range p.Sections {
		fmt.Fprintf(&b, "## %s\n\n", sec.Heading)
		for _, bullet := range sec.Bullets {
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(bullet))
		}
		b.WriteString("\n")
	}
	if len(p.Risks) > 0 {
		b.WriteString("## Risks & Open Questions\n\n")
		for _, r := range p.Risks {
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(r))
		}
		b.WriteString("\n")
	}
	if len(p.NextSteps) > 0 {
		b.WriteString("## Next Steps\n\n")
		for _, step := range p.NextSteps {
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(step))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func renderFlashcardsMD(kbName string, p FlashcardsPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Title)
	fmt.Fprintf(&b, "> Knowledge Base: %s\n\n", kbName)
	if strings.TrimSpace(p.Summary) != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(p.Summary))
	}
	for i, c := range p.Cards {
		fmt.Fprintf(&b, "### %d. [%s] %s\n\n", i+1, c.Tag, strings.TrimSpace(c.Question))
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(c.Answer))
		if strings.TrimSpace(c.KeyPoint) != "" {
			fmt.Fprintf(&b, "> 要点：%s\n\n", strings.TrimSpace(c.KeyPoint))
		}
	}
	return b.String()
}

func appendProvenanceFooter(md string, citations []db.Citation) string {
	if len(citations) == 0 {
		return md
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(md, "\n"))
	b.WriteString("\n\n---\n\n## Verified Sources\n\n")
	for _, c := range citations {
		loc := fmt.Sprintf("§%d · L%d–%d", c.SectionNo, c.StartLine, c.EndLine)
		if c.Heading != "" && c.Heading != "正文" {
			fmt.Fprintf(&b, "- **[%s]** `%s` · %s (%s)\n", c.Marker, c.DocTitle, c.Heading, loc)
		} else {
			fmt.Fprintf(&b, "- **[%s]** `%s` (%s)\n", c.Marker, c.DocTitle, loc)
		}
	}
	return b.String()
}
