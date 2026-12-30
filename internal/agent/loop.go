package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"payabase/eval/trace"
	"payabase/internal/db"
	"payabase/internal/llm"
)

const (
	defaultMaxToolRounds = 5
	defaultHistoryLimit  = 12
)

// Event represents one typed SSE event emitted during an Agent run.
type Event struct {
	Type string
	Data any
}

// EmitFunc delivers a live SSE event to the caller.
type EmitFunc func(Event) error

// RunRequest carries inputs for a single user chat turn.
type RunRequest struct {
	KBID           string
	DocIDs         []string
	ModelCfg       llm.ModelConfig
	History        []db.Message
	UserQuery      string
	MaxRounds      int
	ConversationID string
	ModelLabel     string
	SkipTrace      bool // evaluation runs already persist their own per-case diagnostics
}

// RunResult summarizes the completed turn for DB persistence.
type RunResult struct {
	Answer    string
	Citations []db.Citation
	ToolTrace []db.ToolTraceItem
	ScopeMeta *db.ScopeMeta
	LatencyMS int64
	FastPath  bool
	TraceID   string
	Trace     *trace.Trace
}

// Runner orchestrates the Agentic retrieval + streaming generation loop.
type Runner struct {
	store     *db.Store
	llmClient llm.Client
	traces    *trace.Store
}

func NewRunner(store *db.Store, llmClient llm.Client) *Runner {
	return &Runner{
		store:     store,
		llmClient: llmClient,
		traces:    trace.NewStore(store.RawDB()),
	}
}

// Run executes one agentic conversation turn, streaming deltas and tool status events in real time.
func (r *Runner) Run(ctx context.Context, req RunRequest, emit EmitFunc) (out *RunResult, retErr error) {
	start := time.Now()
	maxRounds := req.MaxRounds
	if maxRounds <= 0 {
		maxRounds = defaultMaxToolRounds
	}
	if emit == nil {
		emit = func(Event) error { return nil }
	}

	registry := NewCitationRegistry()
	modelLabel := strings.TrimSpace(req.ModelLabel)
	if modelLabel == "" {
		modelLabel = req.ModelCfg.ModelName
	}
	tr := &trace.Trace{
		ID:             trace.NewID(),
		Kind:           trace.KindAsk,
		KBID:           req.KBID,
		ConversationID: req.ConversationID,
		Label:          trimRunes(strings.TrimSpace(req.UserQuery), 120),
		ModelLabel:     modelLabel,
		Status:         trace.StatusOK,
		Spans:          trace.NewSpans(),
		CreatedAt:      time.Now().UTC(),
	}
	var (
		scopeMS, fastReadMS, ftsMS, readMS, llmMS, ttftMS, citeMS int64
		citationCount, hallucinatedCount                          int
		llmCalls, toolRounds                                      int
		inputTokens, outputTokens, totalTokens                    int
		usageAllReported, sawUsage, ttftSet                       bool
		fastPath                                                  bool
		toolTrace                                                 []db.ToolTraceItem
		usedCitations                                             []db.Citation
	)
	usageAllReported = true
	defer func() {
		ftsCalled := false
		for _, item := range toolTrace {
			if item.Tool == "search_kb" {
				ftsCalled = true
				ftsMS += item.DurationMS
			} else {
				readMS += item.DurationMS
			}
		}
		readMS += fastReadMS

		tr.TotalMS = time.Since(start).Milliseconds()
		tr.TTFTMS = ttftMS
		tr.LLMCalls = llmCalls
		tr.InputTokens = inputTokens
		tr.OutputTokens = outputTokens
		tr.TotalTokens = totalTokens
		tr.UsageReported = llmCalls > 0 && usageAllReported && sawUsage
		tr.CitationCount = citationCount
		tr.HallucinatedCitationCount = hallucinatedCount
		tr.ToolRounds = toolRounds
		tr.FastPath = fastPath
		tr.Evidence = toTraceCitations(registry.All())
		tr.Citations = toTraceCitations(usedCitations)

		trace.SetSpan(tr.Spans, trace.SpanScope, scopeMS, trace.SpanStatusOK, "")
		if ftsCalled {
			trace.SetSpan(tr.Spans, trace.SpanFTS, ftsMS, trace.SpanStatusOK, "")
		} else if fastPath {
			trace.SetSpan(tr.Spans, trace.SpanFTS, 0, trace.SpanStatusSkipped, "Fast Path 未使用全文检索")
		} else {
			trace.SetSpan(tr.Spans, trace.SpanFTS, 0, trace.SpanStatusSkipped, "本次未调用全文检索")
		}
		trace.SetSpan(tr.Spans, trace.SpanRead, readMS, trace.SpanStatusOK, "")
		llmDetail := fmt.Sprintf("%d 次模型调用", llmCalls)
		if ttftSet {
			llmDetail += fmt.Sprintf("，首字 %dms", ttftMS)
		}
		trace.SetSpan(tr.Spans, trace.SpanLLM, llmMS, trace.SpanStatusOK, llmDetail)
		trace.SetSpan(tr.Spans, trace.SpanCiteCheck, citeMS, trace.SpanStatusOK, "")
		if retErr != nil {
			if errors.Is(retErr, context.Canceled) {
				tr.Status = trace.StatusCanceled
			} else {
				tr.Status = trace.StatusError
			}
			tr.ErrorMessage = retErr.Error()
		}

		if !req.SkipTrace {
			saveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if err := r.traces.Insert(saveCtx, tr); err != nil {
				log.Printf("trace: save ask trace failed: %v", err)
			}
			cancel()
		}
		if out != nil {
			out.TraceID = tr.ID
			out.Trace = tr
		}
	}()
	// Measure recent history size to gate Fast Path full-text injection.
	historyChars := 0
	for _, m := range req.History {
		historyChars += utf8.RuneCountInString(m.Content)
	}

	// Build System Prompt & choose Fast Path vs Tool Path vs General Chat.
	systemPrompt := generalSystemPrompt
	var tools []llm.ToolDef
	var toolbox *ToolBox
	var scopeMeta *db.ScopeMeta
	explicitScope := len(req.DocIDs) > 0
	scopeMS = time.Since(start).Milliseconds()

	if req.KBID != "" {
		kb, err := r.store.GetKB(ctx, req.KBID)
		if err == nil && kb.DocCount > 0 {
			loadStart := time.Now()
			allDocs, err := r.store.ListDocuments(ctx, kb.ID, "")
			if err != nil {
				return nil, fmt.Errorf("load kb docs: %w", err)
			}
			scopedDocs := db.FilterDocsByIDs(allDocs, req.DocIDs)
			if len(scopedDocs) > 0 {
				scopedChars := 0
				scopedIDs := make([]string, 0, len(scopedDocs))
				scopedTitles := make([]string, 0, len(scopedDocs))
				for _, d := range scopedDocs {
					scopedChars += d.CharCount
					scopedIDs = append(scopedIDs, d.ID)
					scopedTitles = append(scopedTitles, d.Title)
				}

				data := PromptData{
					KBName:         kb.Name,
					DocCount:       len(scopedDocs),
					TotalChars:     scopedChars,
					OutlineSummary: BuildOutlineSummary(scopedDocs),
				}
				scopeMS = time.Since(start).Milliseconds()

				if ShouldUseFastPath(scopedChars, historyChars) {
					var filterIDs []string
					if explicitScope {
						filterIDs = scopedIDs
					}
					fastReadStart := time.Now()
					sections, err := r.store.GetKBSectionsForFastPathScoped(ctx, kb.ID, filterIDs)
					fastReadMS = time.Since(fastReadStart).Milliseconds()
					if err != nil {
						return nil, fmt.Errorf("load fast path sections: %w", err)
					}
					data.FullContent = BuildFastPathContent(sections, registry)
					fastPath = true
					tools = nil // Omit tool definitions completely in Fast Path!
					scopeMeta = &db.ScopeMeta{
						ScopedDocs:      len(scopedDocs),
						TotalDocs:       len(allDocs),
						ScopedDocIDs:    scopedIDs,
						ScopedDocTitles: scopedTitles,
						FTSMS:           time.Since(loadStart).Milliseconds(),
						FastPath:        true,
					}
				} else {
					toolbox = NewToolBox(r.store, kb.ID, registry)
					if explicitScope {
						toolbox.WithDocIDs(scopedIDs)
					}
					tools = toolbox.Definitions()
					scopeMeta = &db.ScopeMeta{
						ScopedDocs:      len(scopedDocs),
						TotalDocs:       len(allDocs),
						ScopedDocIDs:    scopedIDs,
						ScopedDocTitles: scopedTitles,
						FTSMS:           time.Since(loadStart).Milliseconds(),
						FastPath:        false,
					}
				}

				_ = emit(Event{Type: "scope", Data: scopeMeta})

				rendered, err := RenderKBSystemPrompt(data)
				if err != nil {
					return nil, fmt.Errorf("render system prompt: %w", err)
				}
				systemPrompt = rendered
			}
		}
	}

	// Assemble conversation messages.
	messages := make([]llm.Message, 0, len(req.History)+2)
	messages = append(messages, llm.Message{Role: "system", Content: systemPrompt})
	for _, h := range req.History {
		if h.Role != "user" && h.Role != "assistant" {
			continue
		}
		if strings.TrimSpace(h.Content) == "" {
			continue
		}
		messages = append(messages, llm.Message{
			Role:    h.Role,
			Content: h.Content,
		})
	}
	messages = append(messages, llm.Message{Role: "user", Content: req.UserQuery})

	var finalAnswer strings.Builder

	emitDelta := func(delta string) error {
		if delta == "" {
			return nil
		}
		finalAnswer.WriteString(delta)
		return emit(Event{
			Type: "delta",
			Data: map[string]string{"content": delta},
		})
	}

	// Main Agentic loop (maxRounds tool iterations).
	roundsUsed := 0
	toolRounds = 0
	callModel := func(msgs []llm.Message, toolDefs []llm.ToolDef) (*llm.ChatResult, error) {
		callStart := time.Now()
		llmCalls++
		res, err := r.llmClient.ChatStream(ctx, req.ModelCfg, msgs, toolDefs, emitDelta)
		llmMS += time.Since(callStart).Milliseconds()
		if err != nil {
			usageAllReported = false
			return nil, err
		}
		if !ttftSet {
			ttftMS = res.TTFTMS
			ttftSet = true
		}
		if res.Usage.Reported {
			sawUsage = true
			inputTokens += res.Usage.PromptTokens
			outputTokens += res.Usage.CompletionTokens
			totalTokens += res.Usage.TotalTokens
			if totalTokens == 0 {
				totalTokens = inputTokens + outputTokens
			}
		} else {
			usageAllReported = false
		}
		return res, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		res, err := callModel(messages, tools)
		if err != nil {
			return nil, err
		}

		if len(res.ToolCalls) == 0 || toolbox == nil {
			break
		}

		roundsUsed++
		toolRounds = roundsUsed
		messages = append(messages, llm.Message{
			Role:      "assistant",
			Content:   res.Content,
			ToolCalls: res.ToolCalls,
		})

		// Fold any intermediate transition monologue emitted before tool_calls into ToolTrace
		// and reset the final answer buffer so the answer body always starts cleanly at the conclusion.
		if preamble := strings.TrimSpace(res.Content); preamble != "" {
			noteItem := db.ToolTraceItem{
				Tool:    "note",
				Summary: preamble,
			}
			toolTrace = append(toolTrace, noteItem)
			_ = emit(Event{Type: "tool_end", Data: noteItem})
		}
		if finalAnswer.Len() > 0 {
			finalAnswer.Reset()
			_ = emit(Event{
				Type: "answer_reset",
				Data: map[string]string{"note": strings.TrimSpace(res.Content)},
			})
		}

		for _, tc := range res.ToolCalls {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			toolStart := time.Now()
			_ = emit(Event{
				Type: "tool_start",
				Data: map[string]any{
					"tool": tc.Name,
					"args": tc.Arguments,
				},
			})

			output, summary, parsedArgs := toolbox.Execute(ctx, tc.Name, tc.Arguments)
			durMS := time.Since(toolStart).Milliseconds()

			item := db.ToolTraceItem{
				Tool:       tc.Name,
				Args:       parsedArgs,
				Summary:    summary,
				DurationMS: durMS,
			}
			toolTrace = append(toolTrace, item)

			_ = emit(Event{
				Type: "tool_end",
				Data: item,
			})

			messages = append(messages, llm.Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    output,
			})
		}

		if roundsUsed >= maxRounds {
			// Force final synthesis without tools so the user always gets an answer.
			messages = append(messages, llm.Message{
				Role:    "system",
				Content: "已达到最大检索轮数上限，请立即基于目前已读取的证据输出最终回答并标注引用。",
			})
			if _, err := callModel(messages, nil); err != nil {
				return nil, err
			}
			break
		}
	}

	answer := strings.TrimSpace(finalAnswer.String())
	citeStart := time.Now()
	citations := registry.ExtractUsed(answer)
	usedCitations = citations
	hallucinatedCount = registry.CountUnregistered(answer)
	citationCount = len(citations)
	citeMS = time.Since(citeStart).Milliseconds()

	if scopeMeta != nil && toolbox != nil {
		scopeMeta.FTSMS += toolbox.FTSMS()
		accessedIDs, accessedTitles := toolbox.AccessedDocs()
		if !explicitScope && len(accessedIDs) > 0 {
			scopeMeta.ScopedDocs = len(accessedIDs)
			scopeMeta.ScopedDocIDs = accessedIDs
			scopeMeta.ScopedDocTitles = accessedTitles
		}
		_ = emit(Event{Type: "scope", Data: scopeMeta})
	}

	if err := emit(Event{Type: "citations", Data: citations}); err != nil {
		return nil, err
	}

	if toolTrace == nil {
		toolTrace = []db.ToolTraceItem{}
	}

	return &RunResult{
		Answer:    answer,
		Citations: citations,
		ToolTrace: toolTrace,
		ScopeMeta: scopeMeta,
		LatencyMS: time.Since(start).Milliseconds(),
		FastPath:  fastPath,
	}, nil
}

func toTraceCitations(in []db.Citation) []trace.Citation {
	out := make([]trace.Citation, 0, len(in))
	for _, c := range in {
		out = append(out, trace.Citation{
			Marker: c.Marker, DocID: c.DocID, DocTitle: c.DocTitle,
			SectionNo: c.SectionNo, Heading: c.Heading,
			StartLine: c.StartLine, EndLine: c.EndLine, Snippet: c.Snippet,
		})
	}
	return out
}
