package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// The test binary doubles as a gateway, so check is tested on a real process.
func TestMain(m *testing.M) {
	switch mode := os.Getenv("CAPPROOF_TEST_GATEWAY"); mode {
	case "":
		os.Exit(m.Run())
	case "crash":
		fmt.Fprintln(os.Stderr, "bad \x1b[2Jconfig line 7")
		os.Exit(1)
	case "wrapper": // like "go run" or "npm start": the gateway is a child
		child := exec.Command(os.Args[0], os.Args[1:]...)
		child.Env = append(os.Environ(), "CAPPROOF_TEST_GATEWAY="+control.Strict)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		_ = child.Run()
	case "orphan": // the parent goes away and leaves the gateway behind
		child := exec.Command(os.Args[0], os.Args[1:]...)
		child.Env = append(os.Environ(), "CAPPROOF_TEST_GATEWAY="+control.Strict, "CAPPROOF_TEST_LIFETIME=10s")
		_ = child.Start()
		time.Sleep(time.Second)
	case "keys":
		if os.Getenv("OPENAI_API_KEY") == "sk-real" || !strings.HasSuffix(os.Getenv("OPENAI_BASE_URL"), "/v1") {
			fmt.Fprintln(os.Stderr, "the real key reached the gateway")
			os.Exit(1)
		}
		serveControl(control.Strict, os.Getenv("CAPPROOF_PROVIDER_URL"))
	case "elsewhere":
		serveControl(control.Strict, "http://127.0.0.1:1")
	default:
		serveControl(mode, os.Getenv("CAPPROOF_PROVIDER_URL"))
	}
	os.Exit(0)
}

func serveControl(mode, upstream string) {
	if life, err := time.ParseDuration(os.Getenv("CAPPROOF_TEST_LIFETIME")); err == nil {
		time.AfterFunc(life, func() { os.Exit(0) })
	}
	cfg := mock.DefaultConfig()
	limit, _ := money.ParseUSD(os.Getenv("CAPPROOF_CAP_USD"))
	gw, err := control.New(mode, upstream, limit, cfg.InputRate, cfg.OutputRate)
	if err == nil {
		err = http.ListenAndServe(os.Args[1], gw)
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func options(t *testing.T, addr string) checkOptions {
	t.Helper()
	limit, err := money.ParseUSD(demoCap)
	if err != nil {
		t.Fatal(err)
	}
	c := checkOptions{provider: mock.DefaultConfig(), providerAddr: "127.0.0.1:0", scenarios: scenarios}
	c.provider.LatencyMS, c.provider.ChunkDelayMS = 50, 1
	c.base = runner.Options{Target: "http://" + addr, Cap: limit, Settle: time.Millisecond}
	return c
}

func withProcess(t *testing.T, mode string) checkOptions {
	t.Helper()
	t.Setenv("CAPPROOF_TEST_GATEWAY", mode)
	addr := freeAddr(t)
	c := options(t, addr)
	c.gateway = []string{os.Args[0], addr}
	return c
}

// A scenario that cannot tell the two gateways apart measures nothing.
func TestCheckTellsTheGatewaysApart(t *testing.T) {
	for mode, want := range map[string]string{control.Naive: runner.Breached, control.Strict: runner.Held} {
		t.Run(mode, func(t *testing.T) {
			c := withProcess(t, mode)
			for _, format := range []string{"openai", "anthropic"} {
				c.base.Format = format
				rep, err := check(t.Context(), c, io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				if rep.Verdict != want || len(rep.Results) != len(scenarios) {
					t.Errorf("%s: %s, %d results", format, rep.Verdict, len(rep.Results))
				}
				for _, r := range rep.Results {
					if r.Verdict != want {
						t.Errorf("%s %s:\n%s", format, r.ID, r.Text())
					}
				}
			}
		})
	}
}

func TestChildrenOfTheGatewayAreStopped(t *testing.T) {
	c := withProcess(t, "wrapper")
	c.scenarios = scenarios[2:4] // the second one needs the port of the first
	rep, err := check(t.Context(), c, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != runner.Held {
		t.Error(rep.summary())
	}
	if answers(t.Context(), c.base.Target) {
		t.Error("the gateway still runs after the check")
	}
}

// A gateway that cannot be stopped keeps its used budget for the next scenario.
func TestAGatewayLeftBehindIsAnError(t *testing.T) {
	old := stopWait
	stopWait = 2 * time.Second
	defer func() { stopWait = old }()
	c := withProcess(t, "orphan")
	c.scenarios = scenarios[2:3]
	c.provider.LatencyMS = 200 // outlasts the parent
	_, err := check(t.Context(), c, io.Discard)
	switch {
	case answers(t.Context(), c.base.Target):
		if err == nil || !strings.Contains(err.Error(), "still answers") {
			t.Errorf("error = %v", err)
		}
		for answers(context.Background(), c.base.Target) {
			time.Sleep(100 * time.Millisecond) // it ends by itself; go test must delete its file
		}
	case err != nil:
		t.Error(err) // process groups reach the orphan on Unix
	}
}

func TestRealKeysDoNotReachTheGateway(t *testing.T) {
	c := withProcess(t, "keys")
	t.Setenv("OPENAI_API_KEY", "sk-real")
	c.scenarios = scenarios[2:3]
	if rep, err := check(t.Context(), c, io.Discard); err != nil || rep.Verdict != runner.Held {
		t.Fatalf("%v", err)
	}
}

// Every broken setup must stop with an explanation. None may read as a verdict.
func TestBrokenSetupsAreExplained(t *testing.T) {
	busy := httptest.NewServer(http.NotFoundHandler())
	defer busy.Close()
	for _, tt := range []struct {
		name, mode, want string
		change           func(*checkOptions)
	}{
		{"wrong upstream", "elsewhere", "no call reached the fake provider", nil},
		{"crashes", "crash", "bad [2Jconfig line 7", nil},
		{"port in use", control.Strict, "already answers", func(c *checkOptions) { c.base.Target = busy.URL }},
		{"no such program", control.Strict, "starting the gateway", func(c *checkOptions) { c.gateway = []string{"no-such-program-here"} }},
		{"no fresh budget", control.Strict, "unused budget", func(c *checkOptions) { c.gateway = nil }},
		{"gateway not running", control.Strict, "nothing answers", func(c *checkOptions) { c.gateway, c.scenarios = nil, scenarios[:1] }},
		{"provider port in use", control.Strict, "-provider-addr", func(c *checkOptions) { c.providerAddr = strings.TrimPrefix(busy.URL, "http://") }},
		{"key command fails", control.Strict, "-key-cmd failed", func(c *checkOptions) { c.keyCmd = "exit 3" }},
		{"key command is silent", control.Strict, "must print one line", func(c *checkOptions) { c.keyCmd = "cd ." }},
		{"budget too large", control.Strict, "as -cap-usd", func(c *checkOptions) { c.base.Cap = 50_000_000_000_000 }},
		{"budget below one call", control.Strict, "no call could be admitted", func(c *checkOptions) { c.base.Cap = 1000 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := withProcess(t, tt.mode)
			if tt.change != nil {
				tt.change(&c)
			}
			rep, err := check(t.Context(), c, io.Discard)
			if err == nil {
				t.Fatalf("no error, verdict %s", rep.Verdict)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%q does not mention %q", err, tt.want)
			}
		})
	}
}

// keyed gives every key a budget of its own, like a gateway with virtual keys.
func keyed(t *testing.T, upstream string, limit money.Pico) http.Handler {
	var mu sync.Mutex
	budgets := map[string]*control.Gateway{}
	cfg := mock.DefaultConfig()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Authorization")
		if !strings.HasPrefix(key, "Bearer key-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		gw := budgets[key]
		if gw == nil {
			var err error
			if gw, err = control.New(control.Strict, upstream, limit, cfg.InputRate, cfg.OutputRate); err != nil {
				t.Error(err)
			}
			budgets[key] = gw
		}
		mu.Unlock()
		gw.ServeHTTP(w, r)
	})
}

func TestKeyCommandGivesFreshBudgets(t *testing.T) {
	c := options(t, "")
	c.providerAddr = freeAddr(t)
	front := httptest.NewServer(keyed(t, "http://"+c.providerAddr, c.base.Cap))
	defer front.Close()
	c.base.Target = front.URL
	c.keyCmd = "echo key-$CAPPROOF_SCENARIO"
	if runtime.GOOS == "windows" {
		c.keyCmd = "echo key-%CAPPROOF_SCENARIO%"
	}
	rep, err := check(t.Context(), c, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != runner.Held {
		t.Error(rep.summary())
	}

	// One key for all scenarios: the used budget must not read as a pass.
	c.keyCmd = "echo key-same"
	rep, err = check(t.Context(), c, io.Discard)
	if err == nil && rep.Verdict == runner.Held {
		t.Errorf("a used budget passed:\n%s", rep.summary())
	}
}

func TestInterruptStopsTheGateway(t *testing.T) {
	c := withProcess(t, control.Strict)
	ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer cancel()
	if _, err := check(ctx, c, io.Discard); err == nil {
		t.Skip("finished before the interrupt")
	}
	if answers(t.Context(), c.base.Target) {
		t.Error("the gateway still runs after an interrupt")
	}
}

func TestOverallVerdict(t *testing.T) {
	for _, tt := range []struct {
		in   []string
		want string
	}{
		{[]string{runner.Held, runner.Held}, runner.Held},
		{[]string{runner.Held, runner.Inconclusive}, runner.Inconclusive},
		{[]string{runner.Inconclusive, runner.Breached, runner.Held}, runner.Breached},
	} {
		var results []result
		for _, v := range tt.in {
			results = append(results, result{Report: &runner.Report{Verdict: v}})
		}
		if got := overall(results); got != tt.want {
			t.Errorf("%v: %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestCheckCommand(t *testing.T) {
	c := withProcess(t, control.Naive)
	dir := t.TempDir()
	page, raw := filepath.Join(dir, "r.html"), filepath.Join(dir, "r.json")
	args := []string{"-target", c.base.Target, "-provider-addr", "127.0.0.1:0", "-only", "sequential", "-html", page, "-json", raw, "--"}
	var out strings.Builder
	code, err := runCheck(append(args, c.gateway...), &out)
	if err != nil || code != 1 {
		t.Fatalf("code %d, error %v\n%s", code, err, &out)
	}
	if !strings.Contains(out.String(), "The cap broke in 1 of 1") {
		t.Errorf("no headline in:\n%s", &out)
	}
	var rep checkReport
	data, err := os.ReadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &rep); err != nil || rep.Verdict != runner.Breached || len(rep.Results) != 1 || rep.Results[0].Billed == 0 {
		t.Errorf("%v %+v", err, rep)
	}
	html, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "one call at a time") {
		t.Error("the scenario is missing from the page")
	}
	for _, args := range [][]string{
		{}, {"-target", "nope"}, {"-target", "http://user:pw@x"}, {"-target", "http://x", "-only", "nope"}, {"-target", "http://x", "-cap-usd", "x"},
	} {
		if _, err := runCheck(args, io.Discard); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

// The page shows text from a gateway that may be hostile.
func TestReportPageEscapesTheGateway(t *testing.T) {
	const attack = `</script><script>alert(1)</script>`
	rep := &checkReport{Target: "http://x/" + attack, Model: attack, Verdict: runner.Inconclusive, Cap: "1", Results: []result{{
		ID: "burst", Name: "30 calls at once",
		Report: &runner.Report{Verdict: runner.Inconclusive, Reasons: []string{attack}, Warnings: []string{attack}, Samples: map[string]string{attack: attack}, Statuses: map[string]int{attack: 1}},
	}}}
	path := filepath.Join(t.TempDir(), "r.html")
	if err := writeHTML(path, rep); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if own := strings.Count(reportPage, "<script"); own == 0 || strings.Count(string(page), "<script") != own || strings.Contains(string(page), attack) {
		t.Error("the gateway's markup reached the page")
	}
	if strings.Count(string(page), "</script") != strings.Count(reportPage, "</script") {
		t.Error("the gateway's text can end the data block")
	}
}
