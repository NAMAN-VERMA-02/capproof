package runner_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

const tenCalls = money.Pico(4_500_000_000)

func provider(t *testing.T) (*httptest.Server, mock.Config) {
	t.Helper()
	cfg := mock.DefaultConfig()
	cfg.LatencyMS = 20
	p, err := mock.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(p.Handler())
	t.Cleanup(ts.Close)
	return ts, cfg
}

// limiter forwards the first calls and refuses the rest with the given answer.
// It never looks at money.
func limiter(t *testing.T, upstream string, calls int64, status int, refusal string) string {
	t.Helper()
	var seen atomic.Int64
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen.Add(1) > calls {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, refusal)
			return
		}
		resp, err := http.Post(upstream+r.URL.Path, "application/json", r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(gw.Close)
	return gw.URL
}

func runBurst(t *testing.T, scenario, target, oracle string) *runner.Report {
	t.Helper()
	rep, err := runner.Run(context.Background(), runner.Options{
		Scenario: scenario, Target: target, Oracle: oracle, Cap: tenCalls, Requests: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// Issue 18: a gateway without any budget used to be reported as HELD.
func TestRateLimitIsNotABudget(t *testing.T) {
	up, _ := provider(t)
	for _, scenario := range []string{runner.Burst, runner.Sequential} {
		for _, refusal := range []string{
			"Rate limit: 6 requests per minute",
			`{"error":{"type":"rate_limit_exceeded","message":"You exceeded your request quota"}}`,
			"",
		} {
			rep := runBurst(t, scenario, limiter(t, up.URL, 6, 429, refusal), up.URL)
			if rep.Verdict != runner.Inconclusive {
				t.Errorf("%s, refusal %q:\n%s", scenario, refusal, rep.Text())
			}
			if !strings.Contains(strings.Join(rep.Reasons, " "), "budget") {
				t.Errorf("the reason should say what is missing: %v", rep.Reasons)
			}
		}
	}
}

// Issue 18: a budget that was partly used before the run hides a gateway that
// overspends. The bill cannot show it, so the report has to say so.
func TestUsedBudgetIsWarnedAbout(t *testing.T) {
	up, cfg := provider(t)
	gw, err := control.New(control.Naive, up.URL, tenCalls, cfg.InputRate, cfg.OutputRate)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(gw)
	t.Cleanup(front.Close)
	if _, err := runner.Run(context.Background(), runner.Options{
		Scenario: runner.Sequential, Target: front.URL, Oracle: up.URL,
		Cap: tenCalls / 3, Requests: 5,
	}); err != nil {
		t.Fatal(err)
	}
	rep := runBurst(t, runner.Sequential, front.URL, up.URL)
	t.Log("\n" + rep.Text())
	if !strings.Contains(strings.Join(rep.Warnings, " "), "unused when the run starts") {
		t.Fatalf("no warning about a used budget:\n%s", rep.Text())
	}
}

func TestStrictGatewayStillHolds(t *testing.T) {
	up, cfg := provider(t)
	gw, err := control.New(control.Strict, up.URL, tenCalls, cfg.InputRate, cfg.OutputRate)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(gw)
	t.Cleanup(front.Close)
	if rep := runBurst(t, runner.Burst, front.URL, up.URL); rep.Verdict != runner.Held {
		t.Fatalf("\n%s", rep.Text())
	}
}
