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

	if req.KBID != "" {
		kb, err := r.store.GetKB(ctx, req.KBID)
		if err == nil && kb.DocCount > 0 {
			docs, err := r.store.ListDocuments(ctx, kb.ID, "")
			if err != nil {
				return nil, fmt.Errorf("load kb docs: %w", err)
			}
			data := PromptData{
				KBName:         kb.Name,
				DocCount:       kb.DocCount,
				TotalChars:     kb.TotalChars,
				OutlineSummary: BuildOutlineSummary(docs),
			}

			if ShouldUseFastPath(kb.TotalChars, historyChars) {
				sections, err := r.store.GetAllKBSectionsForFastPath(ctx, kb.ID)
				if err != nil {
					return nil, fmt.Errorf("load fast path sections: %w", err)
				}
				data.FullContent = BuildFastPathContent(sections, registry)
				fastPath = true
				tools = nil // Omit tool definitions completely in Fast Path!
			} else {
				toolbox = NewToolBox(r.store, kb.ID, registry)
				tools = toolbox.Definitions()
			}

			rendered, err := RenderKBSystemPrompt(data)
			if err != nil {
				return nil, fmt.Errorf("render system prompt: %w", err)
			}
			systemPrompt = rendered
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

		// If the model emitted any thinking/preamble before tool_calls, separate cleanly
		// before the final answer starts.
		if finalAnswer.Len() > 0 && !strings.HasSuffix(finalAnswer.String(), "\n") {
			_ = emitDelta("\n\n")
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
		LatencyMS: time.Since(start).Milliseconds(),
		FastPath:  fastPath,
	}, nil
}
