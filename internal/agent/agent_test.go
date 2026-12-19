package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
	"github.com/oscarprdev/my-skills-directory/backend/internal/webfetch"
)

// scriptedProvider replays canned responses and records every request it receives.
type scriptedProvider struct {
	mu        sync.Mutex
	responses []*llm.Response
	errs      []error
	requests  []llm.Request
}

func (p *scriptedProvider) Name() string { return "scripted" }

func (p *scriptedProvider) Complete(_ context.Context, req llm.Request) (*llm.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	i := len(p.requests) - 1
	if i < len(p.errs) && p.errs[i] != nil {
		return nil, p.errs[i]
	}
	if i >= len(p.responses) {
		return &llm.Response{Content: []llm.Block{llm.TextBlock("done")}, StopReason: llm.StopEndTurn}, nil
	}
	return p.responses[i], nil
}

type fakeFetcher map[string]string

func (f fakeFetcher) Fetch(_ context.Context, u string) (*webfetch.Page, error) {
	text, ok := f[u]
	if !ok {
		return nil, fmt.Errorf("fetch %s: HTTP 404", u)
	}
	return &webfetch.Page{URL: u, Title: "Docs", Text: text}, nil
}

type fakeLibrary struct{}

func (fakeLibrary) List() ([]LibrarySkill, error) {
	return []LibrarySkill{{Name: "go-errors", Description: "Go errors", Category: "Go", Tags: []string{"go"}}}, nil
}

func (fakeLibrary) ReadFile(skill, path string) ([]byte, error) {
	if skill == "go-errors" && path == "SKILL.md" {
		return []byte("---\nname: go-errors\n---\n"), nil
	}
	return nil, errors.New("not found")
}

func toolUse(id, name string, input any) llm.Block {
	raw, _ := json.Marshal(input)
	return llm.Block{Type: llm.BlockToolUse, ToolUseID: id, ToolName: name, Input: raw}
}

func newSession(t *testing.T) *Session {
	t.Helper()
	s, err := NewSessions(t.TempDir()).Create()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func collect(events *[]Event) func(Event) {
	return func(e Event) { *events = append(*events, e) }
}

func eventTypes(events []Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.Type
	}
	return out
}

func TestRunBuildsDraftFromDocs(t *testing.T) {
	provider := &scriptedProvider{responses: []*llm.Response{
		{
			StopReason: llm.StopToolUse,
			Content: []llm.Block{
				{Type: "thinking", Raw: json.RawMessage(`{"type":"thinking","thinking":"x","signature":"s"}`)},
				llm.TextBlock("Reading the docs."),
				toolUse("t1", "fetch_url", map[string]string{"url": "https://docs.test/cli"}),
				toolUse("t2", "write_file", map[string]string{"path": "SKILL.md", "content": "---\nname: test-cli\ndescription: Use the test CLI.\n---\n# Test CLI\n"}),
				toolUse("t3", "write_file", map[string]string{"path": "references/flags.md", "content": "# Flags"}),
				toolUse("t4", "set_metadata", map[string]any{"name": "test-cli", "category": "Tooling", "tags": []string{"CLI", "testing"}}),
			},
		},
		{StopReason: llm.StopEndTurn, Content: []llm.Block{llm.TextBlock("Created SKILL.md and references/flags.md.")}},
	}}
	agent := New(provider, fakeLibrary{}, fakeFetcher{"https://docs.test/cli": "# CLI docs"})
	session := newSession(t)

	var events []Event
	if err := agent.Run(context.Background(), session, "Make a skill for https://docs.test/cli", collect(&events)); err != nil {
		t.Fatalf("Run: %v", err)
	}

	files, _ := session.Workspace().Files()
	if len(files) != 2 || files[0].Path != "SKILL.md" || files[1].Path != "references/flags.md" {
		t.Fatalf("draft files = %+v", files)
	}

	want := &Suggestion{Name: "test-cli", Category: "Tooling", Tags: []string{"cli", "testing"}}
	if got := session.Suggestion(); !reflect.DeepEqual(got, want) {
		t.Fatalf("suggestion = %+v, want %+v", got, want)
	}

	if got := eventTypes(events); got[0] != EventUser || got[1] != EventText || got[len(got)-1] != EventDone {
		t.Fatalf("event order = %v", got)
	}

	// The second model call must carry the thinking block back and one result per tool call.
	if len(provider.requests) != 2 {
		t.Fatalf("model calls = %d, want 2", len(provider.requests))
	}
	msgs := provider.requests[1].Messages
	if len(msgs) != 3 || msgs[1].Role != llm.RoleAssistant || msgs[2].Role != llm.RoleUser {
		t.Fatalf("second request roles wrong: %+v", msgs)
	}
	if msgs[1].Content[0].Type != "thinking" {
		t.Fatal("thinking block was not replayed")
	}
	results := msgs[2].Content
	if len(results) != 4 {
		t.Fatalf("tool results = %d, want 4", len(results))
	}
	for i, id := range []string{"t1", "t2", "t3", "t4"} {
		if results[i].ToolUseID != id || results[i].IsError {
			t.Fatalf("result %d = %+v", i, results[i])
		}
	}
	if len(provider.requests[0].Tools) != 8 {
		t.Fatalf("tools offered = %d, want 8", len(provider.requests[0].Tools))
	}
}

func TestRunReturnsToolFailuresToTheModel(t *testing.T) {
	provider := &scriptedProvider{responses: []*llm.Response{{
		StopReason: llm.StopToolUse,
		Content: []llm.Block{
			toolUse("t1", "write_file", map[string]string{"path": "../escape.md", "content": "x"}),
			toolUse("t2", "teleport", map[string]string{}),
			toolUse("t3", "fetch_url", map[string]string{"url": "https://docs.test/missing"}),
			toolUse("t4", "write_file", map[string]string{"path": "SKILL.md", "content": "---\nname: x\nno end"}),
			toolUse("t5", "set_metadata", map[string]any{"name": "Bad Name", "category": "x", "tags": []string{}}),
		},
	}}}
	session := newSession(t)

	var events []Event
	if err := New(provider, fakeLibrary{}, fakeFetcher{}).Run(context.Background(), session, "go", collect(&events)); err != nil {
		t.Fatalf("Run: %v", err)
	}

	results := provider.requests[1].Messages[2].Content
	for i, r := range results {
		if !r.IsError {
			t.Fatalf("result %d should be an error: %+v", i, r)
		}
	}
	if files, _ := session.Workspace().Files(); len(files) != 0 {
		t.Fatalf("no file should be written, got %+v", files)
	}
}

func TestRunProviderErrorKeepsSessionUsable(t *testing.T) {
	provider := &scriptedProvider{errs: []error{llm.ErrNotConfigured}}
	agent := New(provider, fakeLibrary{}, fakeFetcher{})
	session := newSession(t)

	var events []Event
	err := agent.Run(context.Background(), session, "first", collect(&events))
	if !errors.Is(err, llm.ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
	if last := events[len(events)-1]; last.Type != EventError || last.Text == "" {
		t.Fatalf("last event = %+v", last)
	}

	// The next message merges into the pending user turn, so roles still alternate.
	if err := agent.Run(context.Background(), session, "second", func(Event) {}); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	msgs := provider.requests[1].Messages
	if len(msgs) != 1 || msgs[0].Role != llm.RoleUser || len(msgs[0].Content) != 2 {
		t.Fatalf("messages after retry = %+v", msgs)
	}
}

func TestRunRejectsConcurrentMessages(t *testing.T) {
	session := newSession(t)
	session.busy.Store(true)
	err := New(&scriptedProvider{}, fakeLibrary{}, fakeFetcher{}).Run(context.Background(), session, "hi", func(Event) {})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
}

func TestRunStopsAfterMaxSteps(t *testing.T) {
	loop := &llm.Response{StopReason: llm.StopToolUse, Content: []llm.Block{toolUse("t", "list_files", map[string]string{})}}
	provider := &scriptedProvider{responses: []*llm.Response{loop, loop, loop}}
	session := newSession(t)

	var events []Event
	if err := New(provider, fakeLibrary{}, fakeFetcher{}, WithMaxSteps(2)).Run(context.Background(), session, "loop", collect(&events)); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("model calls = %d, want 2", len(provider.requests))
	}
	if e := events[len(events)-2]; e.Type != EventError {
		t.Fatalf("expected a step-limit error before done, got %+v", e)
	}
}

func TestSnapshotRestoresTranscript(t *testing.T) {
	provider := &scriptedProvider{responses: []*llm.Response{
		{StopReason: llm.StopToolUse, Content: []llm.Block{toolUse("t1", "list_skills", map[string]string{})}},
		{StopReason: llm.StopEndTurn, Content: []llm.Block{llm.TextBlock("You already have go-errors.")}},
	}}
	session := newSession(t)
	if err := New(provider, fakeLibrary{}, fakeFetcher{}).Run(context.Background(), session, "check", func(Event) {}); err != nil {
		t.Fatal(err)
	}
	snap, err := session.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{EventUser, EventToolCall, EventToolResult, EventText}
	if got := eventTypes(snap.Transcript); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript = %v, want %v", got, want)
	}
	if snap.Transcript[1].Text != "Checking existing skills" || snap.Busy {
		t.Fatalf("snapshot = %+v", snap)
	}
}
