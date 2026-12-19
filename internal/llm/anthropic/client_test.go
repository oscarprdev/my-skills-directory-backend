package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
)

func TestCompleteSendsToolsAndDecodesToolUse(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") != apiVersion {
			t.Errorf("missing auth headers: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &captured); err != nil {
			t.Errorf("bad JSON: %v", err)
		}
		io.WriteString(w, `{
			"content": [
				{"type": "thinking", "thinking": "plan", "signature": "sig"},
				{"type": "text", "text": "Fetching the docs."},
				{"type": "tool_use", "id": "tu_1", "name": "fetch_url", "input": {"url": "https://example.com"}}
			],
			"stop_reason": "tool_use",
			"usage": {"input_tokens": 12, "output_tokens": 34}
		}`)
	}))
	defer srv.Close()

	client := New("test-key", "claude-test", WithBaseURL(srv.URL))
	resp, err := client.Complete(context.Background(), llm.Request{
		System:   "be helpful",
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.Block{llm.TextBlock("hi")}}},
		Tools:    []llm.ToolSpec{{Name: "fetch_url", Description: "Fetch", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	if captured["model"] != "claude-test" || captured["system"] != "be helpful" {
		t.Fatalf("request = %v", captured)
	}
	tools := captured["tools"].([]any)
	if tools[0].(map[string]any)["input_schema"] == nil {
		t.Fatalf("tool schema not sent: %v", tools)
	}

	if resp.StopReason != llm.StopToolUse || resp.Usage.OutputTokens != 34 {
		t.Fatalf("response meta = %+v", resp)
	}
	if resp.Text() != "Fetching the docs." {
		t.Fatalf("Text() = %q", resp.Text())
	}
	calls := resp.ToolCalls()
	if len(calls) != 1 || calls[0].ToolUseID != "tu_1" || calls[0].ToolName != "fetch_url" {
		t.Fatalf("tool calls = %+v", calls)
	}
	if string(calls[0].Input) != `{"url": "https://example.com"}` {
		t.Fatalf("input = %s", calls[0].Input)
	}
}

func TestEncodeRequestReplaysOpaqueBlocksVerbatim(t *testing.T) {
	thinking := json.RawMessage(`{"type":"thinking","thinking":"plan","signature":"sig"}`)
	req := New("k", "m").encodeRequest(llm.Request{Messages: []llm.Message{
		{Role: llm.RoleAssistant, Content: []llm.Block{{Type: "thinking", Raw: thinking}}},
		{Role: llm.RoleUser, Content: []llm.Block{llm.ToolResultBlock("tu_1", "page text", true)}},
	}})

	if string(req.Messages[0].Content[0]) != string(thinking) {
		t.Fatalf("thinking block changed: %s", req.Messages[0].Content[0])
	}
	var result map[string]any
	if err := json.Unmarshal(req.Messages[1].Content[0], &result); err != nil {
		t.Fatal(err)
	}
	if result["type"] != "tool_result" || result["tool_use_id"] != "tu_1" || result["content"] != "page text" || result["is_error"] != true {
		t.Fatalf("tool_result encoded as %v", result)
	}
	if req.MaxTokens != 16000 {
		t.Fatalf("default max tokens = %d", req.MaxTokens)
	}
}

func TestCompleteErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantCalls int32
		wantType  string
	}{
		{name: "bad request is not retried", status: 400, body: `{"error":{"type":"invalid_request_error","message":"bad"}}`, wantCalls: 1, wantType: "invalid_request_error"},
		{name: "overloaded is retried", status: 529, body: `{"error":{"type":"overloaded_error","message":"busy"}}`, wantCalls: 3, wantType: "overloaded_error"},
		{name: "empty error body", status: 500, body: ``, wantCalls: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				atomic.AddInt32(&calls, 1)
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer srv.Close()

			client := New("k", "m", WithBaseURL(srv.URL), WithRetries(2, time.Millisecond))
			_, err := client.Complete(context.Background(), llm.Request{})

			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != tt.status || apiErr.Type != tt.wantType {
				t.Fatalf("error = %v", err)
			}
			if got := atomic.LoadInt32(&calls); got != tt.wantCalls {
				t.Fatalf("calls = %d, want %d", got, tt.wantCalls)
			}
		})
	}
}

func TestCompleteRecoversAfterTransientFailure(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}))
	defer srv.Close()

	resp, err := New("k", "m", WithBaseURL(srv.URL), WithRetries(2, time.Millisecond)).Complete(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !strings.Contains(resp.Text(), "ok") || resp.StopReason != llm.StopEndTurn {
		t.Fatalf("response = %+v", resp)
	}
}
