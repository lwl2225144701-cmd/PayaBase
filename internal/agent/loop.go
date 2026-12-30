package agent

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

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
	KBID      string
	DocIDs    []string
	ModelCfg  llm.ModelConfig
	History   []db.Message
	UserQuery string
	MaxRounds int
}

// RunResult summarizes the completed turn for DB persistence.
type RunResult struct {
	Answer    string
	Citations []db.Citation
	ToolTrace []db.ToolTraceItem
	ScopeMeta *db.ScopeMeta
	LatencyMS int64
	FastPath  bool
}

// Runner orchestrates the Agentic retrieval + streaming generation loop.
type Runner struct {
	store     *db.Store
	llmClient llm.Client
}

func NewRunner(store *db.Store, llmClient llm.Client) *Runner {
	return &Runner{
		store:     store,
		llmClient: llmClient,
	}
}

// Run executes one agentic conversation turn, streaming deltas and tool status events in real time.
func (r *Runner) Run(ctx context.Context, req RunRequest, emit EmitFunc) (*RunResult, error) {
	start := time.Now()
	maxRounds := req.MaxRounds
	if maxRounds <= 0 {
		maxRounds = defaultMaxToolRounds
	}
	if emit == nil {
		emit = func(Event) error { return nil }
	}

	registry := NewCitationRegistry()

	// Measure recent history size to gate Fast Path full-text injection.
	historyChars := 0
	for _, m := range req.History {
		historyChars += utf8.RuneCountInString(m.Content)
	}

	// Build System Prompt & choose Fast Path vs Tool Path vs General Chat.
	systemPrompt := generalSystemPrompt
	var tools []llm.ToolDef
	var toolbox *ToolBox
	fastPath := false
	var scopeMeta *db.ScopeMeta
	explicitScope := len(req.DocIDs) > 0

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

				if ShouldUseFastPath(scopedChars, historyChars) {
					var filterIDs []string
					if explicitScope {
						filterIDs = scopedIDs
					}
					sections, err := r.store.GetKBSectionsForFastPathScoped(ctx, kb.ID, filterIDs)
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

	var toolTrace []db.ToolTraceItem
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
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		res, err := r.llmClient.ChatStream(ctx, req.ModelCfg, messages, tools, emitDelta)
		if err != nil {
			return nil, err
		}

		if len(res.ToolCalls) == 0 || toolbox == nil {
			break
		}

		roundsUsed++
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
			if _, err := r.llmClient.ChatStream(ctx, req.ModelCfg, messages, nil, emitDelta); err != nil {
				return nil, err
			}
			break
		}
	}

	answer := strings.TrimSpace(finalAnswer.String())
	citations := registry.ExtractUsed(answer)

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
