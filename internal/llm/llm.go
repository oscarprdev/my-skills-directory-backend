// Package llm defines a provider-neutral chat completion contract with tool use.
// Concrete providers (see llm/anthropic) implement Provider and are injected where needed.
package llm

import (
	"context"
	"encoding/json"
	"errors"
)

// Role is who authored a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Block types the agent understands. Providers may return others (for example thinking blocks);
// those are kept opaque in Block.Raw and sent back unchanged.
const (
	BlockText       = "text"
	BlockToolUse    = "tool_use"
	BlockToolResult = "tool_result"
)

// Block is one piece of message content.
type Block struct {
	Type string

	// Text is set for text blocks, and holds the result for tool_result blocks.
	Text string

	// ToolUseID links a tool_use block to its tool_result.
	ToolUseID string
	ToolName  string
	Input     json.RawMessage
	IsError   bool

	// Raw is the provider's original encoding. When set, providers must send it back verbatim
	// so opaque blocks (thinking, signatures) survive multi-turn tool use.
	Raw json.RawMessage
}

// Message is a turn in the conversation.
type Message struct {
	Role    Role
	Content []Block
}

// ToolSpec describes a tool the model may call. InputSchema is a JSON Schema object.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Request is a single completion call.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxTokens int
}

// StopReason explains why the model stopped.
type StopReason string

const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
)

// Usage reports token counts for a call.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// Response is the model's reply.
type Response struct {
	Content    []Block
	StopReason StopReason
	Usage      Usage
}

// Text joins the text blocks of a response.
func (r *Response) Text() string {
	var out string
	for _, b := range r.Content {
		if b.Type == BlockText {
			if out != "" {
				out += "\n\n"
			}
			out += b.Text
		}
	}
	return out
}

// ToolCalls returns the tool_use blocks of a response.
func (r *Response) ToolCalls() []Block {
	var calls []Block
	for _, b := range r.Content {
		if b.Type == BlockToolUse {
			calls = append(calls, b)
		}
	}
	return calls
}

// Provider is the strategy every LLM backend implements.
type Provider interface {
	Name() string
	Complete(ctx context.Context, req Request) (*Response, error)
}

// ErrNotConfigured is returned by the Disabled provider.
var ErrNotConfigured = errors.New("no LLM provider configured: set ANTHROPIC_API_KEY")

// Disabled is the provider used when no credentials are available. It fails every call clearly.
type Disabled struct{}

func (Disabled) Name() string { return "disabled" }

func (Disabled) Complete(context.Context, Request) (*Response, error) {
	return nil, ErrNotConfigured
}

// TextBlock builds a text block.
func TextBlock(text string) Block { return Block{Type: BlockText, Text: text} }

// ToolResultBlock builds the result of a tool call.
func ToolResultBlock(toolUseID, content string, isError bool) Block {
	return Block{Type: BlockToolResult, ToolUseID: toolUseID, Text: content, IsError: isError}
}
