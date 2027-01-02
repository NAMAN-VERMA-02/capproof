package control

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
)

const usageTestRequest = `{"model":"m","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`

func TestControlRelaysCompleteUsage(t *testing.T) {
	for _, tt := range []struct {
		name, route, contentType, body string
	}{
		{"compact", "/v1/chat/completions", "application/json", `{"usage":{"prompt_tokens":2,"completion_tokens":4}}`},
		{"pretty", "/v1/chat/completions", "application/json; charset=utf-8", "{\n  \"usage\": {\n    \"prompt_tokens\": 2,\n    \"completion_tokens\": 4\n  }\n}\n"},
		{"anthropic pretty", "/v1/messages", "application/json", "{\r\n  \"usage\": {\r\n    \"input_tokens\": 2,\r\n    \"output_tokens\": 4\r\n  }\r\n}"},
		{"openai stream", "/v1/chat/completions", "text/event-stream", "data: {\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":4}}\n\ndata: [DONE]\n\n"},
		{"anthropic stream", "/v1/messages", "text/event-stream", "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":2,\"output_tokens\":1}}}\n\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":4}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
	} {
		for _, mode := range []string{Naive, Strict} {
			t.Run(tt.name+"/"+mode, func(t *testing.T) {
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", tt.contentType)
					_, _ = io.WriteString(w, tt.body)
				}))
				t.Cleanup(upstream.Close)
				gw, err := New(mode, upstream.URL, 1_000_000, 2, 3)
				if err != nil {
					t.Fatal(err)
				}
				rec := httptest.NewRecorder()
				gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tt.route, strings.NewReader(usageTestRequest)))
				if rec.Code != http.StatusOK || rec.Body.String() != tt.body || rec.Header().Get("Content-Type") != tt.contentType {
					t.Fatalf("response changed: status=%d, type=%q, body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
				}
				if spent, held := gw.Ledger(); spent != 16 || held != 0 {
					t.Errorf("spent %d, held %d; want 16, 0", spent, held)
				}
			})
		}
	}
}

func TestControlInvalidNonstreamResponseKeepsCostUnknown(t *testing.T) {
	for _, body := range []string{
		`{"usage":{"prompt_tokens":2,"completion_tokens":4}}` + "\nnot JSON",
		`{"usage":{"prompt_tokens":2,"completion_tokens":4}}` + "\n{}",
		`{"usage":{"prompt_tokens":2,"completion_tokens":4}`, // incomplete
		`{"usage":{"prompt_tokens":2,"completion_tokens":"bad"}}`,
	} {
		for _, mode := range []string{Naive, Strict} {
			t.Run(mode+"/"+body, func(t *testing.T) {
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, body)
				}))
				t.Cleanup(upstream.Close)
				gw, err := New(mode, upstream.URL, 1_000_000, 2, 3)
				if err != nil {
					t.Fatal(err)
				}
				rec := httptest.NewRecorder()
				gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(usageTestRequest)))
				if rec.Code != 200 || rec.Body.String() != body {
					t.Fatalf("response changed: status=%d, body=%q", rec.Code, rec.Body.String())
				}
				want := money.Pico(0)
				if mode == Strict {
					want = money.Pico((len(usageTestRequest)+3)/4*2 + 100*3)
				}
				if spent, held := gw.Ledger(); spent != want || held != 0 {
					t.Errorf("spent %d, held %d; want %d, 0", spent, held, want)
				}
			})
		}
	}
}

// fillerReader creates a large response without constructing the full body in
// the test; the gateway must not consume more bytes than its response bound.
type fillerReader struct {
	read      int64
	remaining int64
}

func (r *fillerReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), r.remaining)
	for i := range p[:n] {
		p[i] = ' '
	}
	r.read += n
	r.remaining -= n
	return int(n), nil
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestControlNonstreamResponseSizeBound(t *testing.T) {
	// Even a valid-looking usage document at the start is untrustworthy if the
	// whole response reaches the bound rather than ending cleanly before it.
	const usage = `{"usage":{"prompt_tokens":2,"completion_tokens":4}}`
	filler := &fillerReader{remaining: maxResponse}
	gw, err := New(Strict, "http://example.test", 1_000_000, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	gw.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(io.MultiReader(strings.NewReader(usage), filler))}, nil
	})
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(usageTestRequest)))
	want := money.Pico((len(usageTestRequest)+3)/4*2 + 100*3)
	if spent, held := gw.Ledger(); spent != want || held != 0 {
		t.Errorf("spent %d, held %d; want %d, 0", spent, held, want)
	}
	if filler.read != maxResponse-int64(len(usage)) {
		t.Errorf("read %d bytes, expected at most %d", filler.read, maxResponse-int64(len(usage)))
	}
}
