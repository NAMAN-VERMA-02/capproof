package capd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each of these is billed for more than the bytes in the request can show, so a
// hold based on the body would be too small.
func TestCallsWithoutABoundAreRefused(t *testing.T) {
	const chat, messages = "/v1/chat/completions", "/v1/messages"
	call := func(content string) string {
		return `{"model":"gpt-4o-mini","max_tokens":5,"messages":[{"role":"user","content":` + content + `}]}`
	}
	with := func(field string) string {
		return `{"model":"gpt-4o-mini","max_tokens":5,"messages":[{"role":"user","content":"hi"}],` + field + `}`
	}
	for _, tt := range []struct{ name, path, body string }{
		{"image url", chat, call(`[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]`)},
		{"inline image", chat, call(`[{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}}]`)},
		{"file", chat, call(`[{"type":"file","file":{"file_id":"file-1"}}]`)},
		{"audio", chat, call(`[{"type":"input_audio","input_audio":{"data":"AA==","format":"wav"}}]`)},
		{"earlier audio answer", chat, `{"model":"gpt-4o-mini","max_tokens":5,"messages":[{"role":"assistant","audio":{"id":"audio_1"}}]}`},
		{"anthropic image url", messages, call(`[{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}}]`)},
		{"document url", messages, call(`[{"type":"text","text":"hi"},{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}}]`)},
		{"image in a tool result", messages, call(`[{"type":"tool_result","tool_use_id":"t","content":[{"type":"image","source":{"type":"file","file_id":"f"}}]}]`)},
		{"document in the system prompt", messages, with(`"system":[{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}}]`)},
		{"hidden behind a repeated key", messages, call(`[{"type":"image","type":"text","text":"hi","source":{"type":"url","url":"https://example.com/a.png"}}]`)},
		{"repeated messages", chat, with(`"messages":[{"role":"user","content":"hi"}]`)},
		{"web search tool", messages, with(`"tools":[{"type":"web_search_20250305","name":"web_search"}]`)},
		{"web search options", chat, with(`"web_search_options":{}`)},
		{"mcp servers", messages, with(`"mcp_servers":[{"type":"url","url":"https://example.com"}]`)},
		{"audio output", chat, with(`"modalities":["text","audio"]`)},
		{"prediction", chat, with(`"prediction":{"type":"content","content":"x"}`)},
		{"server side summary", messages, with(`"context_management":{"edits":[{"type":"compact_20260112"}]}`)},
		{"a field nobody has checked", messages, with(`"some_new_field":{"id":"x"}`)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, KeyConfig{BudgetUSD: "1"})
			status, body := do(t, chatRequest(r.target+tt.path, tt.body))
			if status != http.StatusBadRequest {
				t.Errorf("status %d: %s", status, body)
			}
			if got := r.provider.Snapshot(); got.Requests != 0 || got.Rejected != 0 {
				t.Errorf("the call reached the provider: %+v", got)
			}
		})
	}
}

// The checks above must not get in the way of an ordinary agent.
func TestOrdinaryCallsStillPass(t *testing.T) {
	for name, tt := range map[string]struct{ path, body string }{
		"openai agent": {"/v1/chat/completions", `{"model":"gpt-4o-mini","max_completion_tokens":5,"temperature":0,"seed":1,"user":"u","store":false,
			"modalities":["text"],"tool_choice":"auto","parallel_tool_calls":true,"response_format":{"type":"json_object"},
			"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object","properties":{"type":{"type":"string"}}}}}],
			"messages":[{"role":"system","content":"s"},{"role":"user","content":[{"type":"text","text":"an image_url in text"}]},
			{"role":"assistant","content":null,"tool_calls":[{"id":"1","type":"function","function":{"name":"f","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"1","content":"ok"}]}`},
		"anthropic agent": {"/v1/messages", `{"model":"gpt-4o-mini","max_tokens":5,"metadata":{"user_id":"u"},"thinking":{"type":"adaptive"},
			"output_config":{"effort":"low"},"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],
			"context_management":{"edits":[{"type":"clear_thinking_20251015"}]},
			"tools":[{"name":"f","input_schema":{"type":"object"}},{"type":"bash_20250124","name":"bash"}],
			"messages":[{"role":"user","content":"hi"},
			{"role":"assistant","content":[{"type":"thinking","thinking":"x","signature":"s"},{"type":"tool_use","id":"1","name":"f","input":{"type":"image"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":[{"type":"text","text":"ok"}]}]}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, KeyConfig{BudgetUSD: "1"})
			if status, body := do(t, chatRequest(r.target+tt.path, tt.body)); status != http.StatusOK {
				t.Errorf("status %d: %s", status, body)
			}
		})
	}
}

// A provider adds its own prompt when tools are present. The body cannot show it.
func TestToolsRaiseTheHold(t *testing.T) {
	const plain = `{"model":"gpt-4o-mini","max_tokens":1,"messages":[{"role":"user","content":"hi"}],"tools":[]}`
	const tools = `{"model":"gpt-4o-mini","max_tokens":1,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"f"}]}`
	// $0.0001 is 666 input tokens: enough for either body, not for 1000 tokens more.
	r := newRig(t, KeyConfig{BudgetUSD: "0.0001"})
	if status, body := do(t, chatRequest(r.target+"/v1/messages", plain)); status != http.StatusOK {
		t.Errorf("no tools: status %d: %s", status, body)
	}
	if status, body := do(t, chatRequest(r.target+"/v1/messages", tools)); status != http.StatusPaymentRequired {
		t.Errorf("tools: status %d: %s", status, body)
	}
}

func TestOnlyKnownHeadersReachTheProvider(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer upstream.Close()
	ledger, _, err := Open(filepath.Join(t.TempDir(), "l.db"), "NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	server, err := New(Config{
		OpenAIURL: upstream.URL,
		Keys:      []KeyConfig{{Name: "ci", SHA256: HashKey(testKey), BudgetUSD: "1"}},
		Prices:    map[string]ModelPrice{"gpt-4o-mini": {Input: "1", Output: "1"}},
	}, ledger)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(server)
	defer front.Close()
	for _, path := range []string{"/v1/chat/completions", "/v1/models"} {
		req := chatRequest(front.URL+path, goodCall)
		if path == "/v1/models" {
			req.Method, req.Body, req.ContentLength = http.MethodGet, nil, 0
		}
		// The first two choose whose account pays; the rest nobody has checked.
		for _, name := range []string{"OpenAI-Project", "OpenAI-Organization", "X-Goog-Api-Key", "X-Anything"} {
			req.Header.Set(name, "x")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Anthropic-Version", "2023-06-01")
		do(t, req)
		for _, name := range []string{"OpenAI-Project", "OpenAI-Organization", "X-Goog-Api-Key", "X-Anything"} {
			if got.Get(name) != "" {
				t.Errorf("%s: %s crossed", path, name)
			}
		}
		if got.Get("Content-Type") != "application/json" || got.Get("Anthropic-Version") != "2023-06-01" {
			t.Errorf("%s: a needed header is missing: %v", path, got)
		}
	}
}

// Someone without a key must not be able to hold connections open with a body
// that never arrives.
func TestSlowBodyCannotHoldAConnection(t *testing.T) {
	old := bodyTimeout
	bodyTimeout = 300 * time.Millisecond
	defer func() { bodyTimeout = old }()
	r := newRig(t, KeyConfig{})
	for _, tt := range []struct {
		name, path, auth string
		status           int
	}{
		{"no key", "/v1/chat/completions", "", http.StatusUnauthorized},
		{"metered route", "/v1/chat/completions", "Authorization: Bearer " + testKey + "\r\n", http.StatusRequestTimeout},
		{"free route", "/v1/messages/count_tokens", "Authorization: Bearer " + testKey + "\r\n", http.StatusRequestTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn, err := net.Dial("tcp", strings.TrimPrefix(r.target, "http://"))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\n%sContent-Length: 1000\r\n\r\n{", tt.path, tt.auth); err != nil {
				t.Fatal(err)
			}
			checkBodyErrorResponse(t, conn, tt.status)
		})
	}
	checkNoAdmission(t, r)
}

func TestBodyReadErrors(t *testing.T) {
	r := newRig(t, KeyConfig{})
	t.Run("too large", func(t *testing.T) {
		status, body := do(t, chatRequest(r.target+"/v1/chat/completions", strings.Repeat("x", maxBody+1)))
		if status != http.StatusRequestEntityTooLarge {
			t.Errorf("status %d, want 413: %s", status, body)
		}
	})
	t.Run("truncated", func(t *testing.T) {
		conn, err := net.Dial("tcp", strings.TrimPrefix(r.target, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := fmt.Fprintf(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: 1000\r\n\r\n{", testKey); err != nil {
			t.Fatal(err)
		}
		// Send EOF before the advertised body length, but keep reading the response.
		if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
		checkBodyErrorResponse(t, conn, http.StatusBadRequest)
	})
	checkNoAdmission(t, r)
}

func checkBodyErrorResponse(t *testing.T, conn net.Conn, want int) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Errorf("status %d, want %d: %s", resp.StatusCode, want, body)
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		t.Fatalf("the server kept the connection open: %v", err)
	}
}

func checkNoAdmission(t *testing.T, r rig) {
	t.Helper()
	if got := r.provider.Snapshot(); got.Requests != 0 || got.Rejected != 0 {
		t.Errorf("the call reached the provider: %+v", got)
	}
	balance, err := r.ledger.Balance(context.Background(), "key:ci")
	if err != nil {
		t.Fatal(err)
	}
	if balance != (Balance{}) {
		t.Errorf("a body read failure changed the budget: %+v", balance)
	}
}

// The deadline is for the body. An answer may take far longer.
func TestSlowAnswerOutlivesTheBodyDeadline(t *testing.T) {
	old := bodyTimeout
	bodyTimeout = 100 * time.Millisecond
	defer func() { bodyTimeout = old }()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		time.Sleep(600 * time.Millisecond)
		_, _ = io.WriteString(w, `{"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer upstream.Close()
	r := newRig(t, KeyConfig{BudgetUSD: "1"})
	r.server.openai, r.server.anthropic = upstream.URL, upstream.URL
	for _, path := range []string{"/v1/chat/completions", "/v1/messages/count_tokens"} {
		if status, body := do(t, chatRequest(r.target+path, goodCall)); status != 200 || !strings.Contains(body, "usage") {
			t.Errorf("%s: status %d: %q", path, status, body)
		}
	}
}

// Issue 20: an outage of the provider must not eat the budget, but only a call
// that was certainly never sent is free.
func TestOnlyAFailedDialReleasesTheHold(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := "http://" + closed.Addr().String()
	closed.Close()
	hangsUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		panic(http.ErrAbortHandler)
	}))
	defer hangsUp.Close()
	for _, tt := range []struct {
		name, upstream string
		charged        bool
	}{{"nothing listens", nobody, false}, {"hangs up after reading", hangsUp.URL, true}} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, KeyConfig{BudgetUSD: "1"})
			r.server.openai = tt.upstream
			if status, _ := do(t, chatRequest(r.target+"/v1/chat/completions", goodCall)); status != http.StatusBadGateway {
				t.Fatalf("status %d", status)
			}
			b, err := r.ledger.Balance(t.Context(), "key:ci")
			if err != nil {
				t.Fatal(err)
			}
			if b.Held != 0 || (b.Spent > 0) != tt.charged {
				t.Fatalf("spent %s, held %s, want charged = %t", b.Spent, b.Held, tt.charged)
			}
		})
	}
}

// Key "ci" with run "x:y" and key "ci:x" with run "y" would share one budget row.
func TestKeyNamesCannotContainTheSeparator(t *testing.T) {
	ledger, _, err := Open(filepath.Join(t.TempDir(), "l.db"), "NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	if _, err := New(Config{
		OpenAIURL: "http://x", Keys: []KeyConfig{{Name: "ci:x", SHA256: HashKey("a"), BudgetUSD: "1"}},
		Prices: map[string]ModelPrice{"m": {Input: "1", Output: "1"}},
	}, ledger); err == nil {
		t.Fatal("a key name with a colon was accepted")
	}
}
