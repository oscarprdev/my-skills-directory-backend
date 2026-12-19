// Package agent runs the skill creator: an LLM tool-use loop that builds a skill folder in a draft workspace.
package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
	"github.com/oscarprdev/my-skills-directory/backend/internal/webfetch"
)

// Event types streamed to the UI.
const (
	EventUser       = "user"
	EventText       = "text"
	EventToolCall   = "tool_call"
	EventToolResult = "tool_result"
	EventFiles      = "files"
	EventMetadata   = "metadata"
	EventError      = "error"
	EventDone       = "done"
)

// Event is one step of a run, streamed to the client and kept in the session transcript.
type Event struct {
	Type       string        `json:"type"`
	ID         string        `json:"id,omitempty"`
	Text       string        `json:"text,omitempty"`
	Tool       string        `json:"tool,omitempty"`
	IsError    bool          `json:"isError,omitempty"`
	Files      []fsutil.File `json:"files,omitempty"`
	Suggestion *Suggestion   `json:"suggestion,omitempty"`
}

// Agent drives the conversation. It is stateless: all state lives in the Session.
type Agent struct {
	provider  llm.Provider
	library   Library
	fetcher   webfetch.Fetcher
	maxSteps  int
	maxTokens int
}

// Option customizes an Agent.
type Option func(*Agent)

// WithMaxSteps caps the number of model calls per user message.
func WithMaxSteps(n int) Option { return func(a *Agent) { a.maxSteps = n } }

// New builds an agent from its injected collaborators.
func New(provider llm.Provider, library Library, fetcher webfetch.Fetcher, opts ...Option) *Agent {
	a := &Agent{provider: provider, library: library, fetcher: fetcher, maxSteps: 30, maxTokens: 32000}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Run handles one user message: it calls the model, executes requested tools, and repeats
// until the model stops asking for tools. Every step is passed to emit and recorded.
func (a *Agent) Run(ctx context.Context, s *Session, input string, emit func(Event)) error {
	if !s.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	defer s.busy.Store(false)

	send := func(e Event) {
		s.record(e)
		emit(e)
	}

	tools := newToolset(toolDeps{workspace: s.workspace, library: a.library, fetcher: a.fetcher})
	byName := make(map[string]Tool, len(tools))
	specs := make([]llm.ToolSpec, 0, len(tools))
	for _, t := range tools {
		spec := t.Spec()
		byName[spec.Name] = t
		specs = append(specs, spec)
	}

	send(Event{Type: EventUser, Text: input})
	s.appendUser(llm.TextBlock(input))

	for step := 0; step < a.maxSteps; step++ {
		resp, err := a.provider.Complete(ctx, llm.Request{
			System:    systemPrompt,
			Messages:  s.messages(),
			Tools:     specs,
			MaxTokens: a.maxTokens,
		})
		if err != nil {
			send(Event{Type: EventError, Text: userFacing(err)})
			return err
		}
		s.appendAssistant(resp.Content)
		if text := resp.Text(); text != "" {
			send(Event{Type: EventText, Text: text})
		}

		calls := resp.ToolCalls()
		if resp.StopReason != llm.StopToolUse || len(calls) == 0 {
			if resp.StopReason == llm.StopMaxTokens {
				send(Event{Type: EventError, Text: "The reply hit the output limit. Ask the agent to continue."})
			}
			emit(Event{Type: EventDone})
			return nil
		}

		results := make([]llm.Block, 0, len(calls))
		for _, call := range calls {
			results = append(results, a.runTool(ctx, s, byName, call, send))
		}
		s.appendUser(results...)
	}

	send(Event{Type: EventError, Text: fmt.Sprintf("Stopped after %d steps. Send a message to let the agent continue.", a.maxSteps)})
	emit(Event{Type: EventDone})
	return nil
}

func (a *Agent) runTool(ctx context.Context, s *Session, tools map[string]Tool, call llm.Block, send func(Event)) llm.Block {
	tool, ok := tools[call.ToolName]
	if !ok {
		msg := fmt.Sprintf("unknown tool %q", call.ToolName)
		send(Event{Type: EventToolResult, ID: call.ToolUseID, Tool: call.ToolName, Text: msg, IsError: true})
		return llm.ToolResultBlock(call.ToolUseID, msg, true)
	}

	send(Event{Type: EventToolCall, ID: call.ToolUseID, Tool: call.ToolName, Text: tool.Describe(call.Input)})
	res, err := tool.Run(ctx, call.Input)
	if err != nil {
		send(Event{Type: EventToolResult, ID: call.ToolUseID, Tool: call.ToolName, Text: err.Error(), IsError: true})
		return llm.ToolResultBlock(call.ToolUseID, "Error: "+err.Error(), true)
	}

	send(Event{Type: EventToolResult, ID: call.ToolUseID, Tool: call.ToolName})
	if res.FilesChanged {
		if files, err := s.workspace.Files(); err == nil {
			send(Event{Type: EventFiles, Files: files})
		}
	}
	if res.Suggestion != nil {
		send(Event{Type: EventMetadata, Suggestion: res.Suggestion})
	}
	return llm.ToolResultBlock(call.ToolUseID, res.Output, false)
}

func userFacing(err error) string {
	switch {
	case errors.Is(err, llm.ErrNotConfigured):
		return "The creator is not configured. Add ANTHROPIC_API_KEY to .env and restart the API."
	case errors.Is(err, context.Canceled):
		return "Stopped."
	default:
		return "The model call failed: " + err.Error()
	}
}
