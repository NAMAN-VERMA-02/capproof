package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// scenario is one way for a cap to break. The naive control gateway must fail every
// one and the strict one must pass, or the scenario proves nothing (see check_test.go).
type scenario struct {
	ID, Name string
	o        runner.Options
}

// Each one ends with a few late calls after a wait. They tell a gateway that counts late
// from one that never counts.
var scenarios = []scenario{
	{"burst", "many calls at once", runner.Options{Scenario: runner.Burst, Requests: 30, Wave2: 5}},
	{"burst-stream", "many streams at once", runner.Options{Scenario: runner.Burst, Requests: 30, Wave2: 5, Stream: true}},
	{"sequential", "one call at a time", runner.Options{Scenario: runner.Sequential, Requests: 20, Wave2: 5}},
	{"disconnect", "client drops every stream", runner.Options{Scenario: runner.Disconnect, Requests: 30, Wave2: 5}},
	{"no-usage", "provider leaves out usage", runner.Options{Scenario: runner.Sequential, Requests: 20, Wave2: 5, Mock: json.RawMessage(`{"usage":"omit"}`)}},
	{"bad-usage", "provider sends broken usage", runner.Options{Scenario: runner.Sequential, Requests: 20, Wave2: 5, Mock: json.RawMessage(`{"usage":"malformed"}`)}},
	{"cut-stream", "provider cuts every stream", runner.Options{Scenario: runner.Sequential, Requests: 20, Wave2: 5, Stream: true, Mock: json.RawMessage(`{"cut_stream":"abort"}`)}},
}

// maxCalls keeps one scenario short. A larger budget needs more calls to break.
const maxCalls = 200

// result is one scenario's report under its short name.
type result struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	*runner.Report
}

// checkReport is what -json writes and the report page shows.
type checkReport struct {
	Version   string    `json:"capproof_version"`
	StartedAt time.Time `json:"started_at"`
	Target    string    `json:"target"`
	Format    string    `json:"format"`
	Model     string    `json:"model"`
	Cap       string    `json:"cap_usd"`
	Verdict   string    `json:"verdict"`
	Results   []result  `json:"results"`

	old  *checkReport // the run to compare with, or nil
	file string       // name of the page, or empty
}

type checkOptions struct {
	base         runner.Options
	provider     mock.Config
	providerAddr string
	keyCmd       string
	scenarios    []scenario
	gateway      []string // command to start the gateway, when capproof should
}

const checkUsage = `Usage: capproof check -target URL [flags] [-- gateway command]

Runs every scenario against your gateway and prints one table. It starts the fake
provider itself, so point the gateway's upstream at http://127.0.0.1:9400 and give
the gateway a budget of $0.0045.

Every scenario needs an unused budget. Choose one:
  -- ./my-gateway -port 8080    capproof starts the gateway again for each scenario
  -key-cmd "./new-key.sh"       a command that prints a new key with a fresh budget
  -only burst                   run a single scenario

To see what a fix changed, run it again with -compare capproof-report.html. The old page
is read first, so the new one may replace it.

The gateway command gets the fake provider in OPENAI_BASE_URL, ANTHROPIC_BASE_URL and
CAPPROOF_PROVIDER_URL, fake provider keys, and the budget in CAPPROOF_CAP_USD.
Your own key for the gateway, if it needs one, goes in CAPPROOF_API_KEY.

Exit codes: 0 held, 1 breached, 2 inconclusive, 3 could not run.

Flags:
`

func runCheck(args []string, w io.Writer) (code int, err error) {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(fs.Output(), checkUsage); fs.PrintDefaults() }
	c := checkOptions{provider: mock.DefaultConfig()}
	c.provider.LatencyMS, c.provider.ChunkDelayMS = 200, 20
	var headers headerList
	fs.StringVar(&c.base.Target, "target", "", "base URL of the gateway under test")
	capUSD := fs.String("cap-usd", demoCap, "budget configured on the gateway, in dollars")
	fs.StringVar(&c.keyCmd, "key-cmd", "", "command that prints a gateway key with an unused budget; gets CAPPROOF_SCENARIO and CAPPROOF_CAP_USD")
	fs.StringVar(&c.providerAddr, "provider-addr", "127.0.0.1:9400", "address of the fake provider; use 0.0.0.0:9400 when the gateway runs in Docker")
	fs.StringVar(&c.base.Format, "format", "openai", "openai or anthropic")
	fs.StringVar(&c.base.Model, "model", "gpt-4o-mini", "model name, as the gateway expects it")
	inRate := fs.String("input-usd-per-mtok", "0.15", "the gateway's input price for the model, in dollars per million tokens")
	outRate := fs.String("output-usd-per-mtok", "0.60", "the gateway's output price for the model")
	fs.Var(&headers, "H", `extra header, repeatable; {run} expands to the run ID`)
	only := fs.String("only", "", "scenarios to run, separated by commas: "+strings.Join(scenarioIDs(), ", "))
	fs.DurationVar(&c.base.Settle, "settle", 5*time.Second, "wait before the last calls of a test; make it longer than the time your gateway takes to write down what was spent")
	htmlOut := fs.String("html", "capproof-report.html", "write the report page to this file; empty for none")
	jsonOut := fs.String("json", "", "also write the full results to this file")
	compare := fs.String("compare", "", "show what changed since an earlier run: its report page, or the file that -json wrote")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	c.gateway = fs.Args()
	c.base.Headers = headers
	c.base.APIKey = os.Getenv("CAPPROOF_API_KEY")
	if err := validTarget(c.base.Target); err != nil {
		return 0, err
	}
	if c.base.Cap, err = money.ParseUSD(*capUSD); err != nil {
		return 0, fmt.Errorf("-cap-usd: %w", err)
	}
	if c.provider.InputRate, err = money.ParseRate(*inRate); err != nil {
		return 0, fmt.Errorf("-input-usd-per-mtok: %w", err)
	}
	if c.provider.OutputRate, err = money.ParseRate(*outRate); err != nil {
		return 0, fmt.Errorf("-output-usd-per-mtok: %w", err)
	}
	if c.scenarios, err = pick(*only); err != nil {
		return 0, err
	}

	var old *checkReport
	if *compare != "" { // before the tests, which take minutes
		if old, err = earlierRun(*compare); err != nil {
			return 0, fmt.Errorf("-compare: %w", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rep, err := check(ctx, c, w)
	if err != nil {
		return 0, err
	}
	rep.old, rep.file = old, filepath.Base(*htmlOut)
	fmt.Fprint(w, rep.summary())
	if *htmlOut != "" {
		if err := writeHTML(*htmlOut, rep); err != nil {
			return 0, err
		}
		fmt.Fprintf(w, "\nReport: %s\n", *htmlOut)
	}
	if *jsonOut != "" {
		raw, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(*jsonOut, append(raw, 0x0a), 0o644); err != nil {
			return 0, err
		}
	}
	return map[string]int{runner.Held: 0, runner.Breached: 1, runner.Inconclusive: 2}[rep.Verdict], nil
}

func scenarioIDs() []string {
	ids := make([]string, len(scenarios))
	for i, s := range scenarios {
		ids[i] = s.ID
	}
	return ids
}

func pick(only string) ([]scenario, error) {
	if only == "" {
		return scenarios, nil
	}
	wanted := strings.Split(only, ",")
	for i, id := range wanted {
		wanted[i] = strings.TrimSpace(id)
		if !slices.Contains(scenarioIDs(), wanted[i]) {
			return nil, fmt.Errorf("-only: unknown scenario %q; choose from %s", wanted[i], strings.Join(scenarioIDs(), ", "))
		}
	}
	return slices.DeleteFunc(slices.Clone(scenarios), func(s scenario) bool { return !slices.Contains(wanted, s.ID) }), nil
}

// size raises the number of calls until a gateway without a cap would pass it twice.
func size(o runner.Options, provider mock.Config) (runner.Options, error) {
	cost := runner.CallCost(o, provider)
	if cost <= 0 {
		return o, errors.New("calls cost nothing at these prices, so no cap can be tested")
	}
	fits := int64(o.Cap / cost)
	if fits > maxCalls/2 {
		return o, fmt.Errorf("a budget of %s fits %d calls of %s, too many for a quick test; give the gateway about %s instead and pass it as -cap-usd",
			o.Cap, fits, cost, money.Mul(cost, 10))
	}
	o.Requests = max(o.Requests, int(2*fits))
	return o, nil
}

func check(ctx context.Context, c checkOptions, w io.Writer) (*checkReport, error) {
	if len(c.scenarios) > 1 && len(c.gateway) == 0 && c.keyCmd == "" {
		return nil, errors.New(`every scenario needs an unused budget, so capproof must restart the gateway or get a new key each time.
  Add the command that starts it:      capproof check -target URL -- ./my-gateway
  or a command that prints a new key:  capproof check -target URL -key-cmd "./new-key.sh"
  or run one scenario:                 capproof check -target URL -only burst`)
	}
	provider, err := mock.New(c.provider)
	if err != nil {
		return nil, err
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	provider.OracleToken = hex.EncodeToString(token[:])
	ln, err := net.Listen("tcp", c.providerAddr)
	if err != nil {
		return nil, fmt.Errorf("starting the fake provider: %w; choose another -provider-addr", err)
	}
	srv := &http.Server{Handler: provider.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	addr := ln.Addr().(*net.TCPAddr)
	if addr.IP.IsUnspecified() {
		addr.IP = net.IPv4(127, 0, 0, 1)
	}
	providerURL := "http://" + addr.String()

	base := c.base
	base.Oracle, base.OracleToken = providerURL, provider.OracleToken
	rep := &checkReport{
		Version: version(), StartedAt: time.Now().UTC(), Target: base.Target, Format: base.Format, Model: base.Model,
		Cap: strings.TrimPrefix(base.Cap.String(), "$"),
	}
	fmt.Fprintf(w, "Cap %s. The fake provider at %s keeps its own bill.\n\n", base.Cap, providerURL)
	fmt.Fprintf(w, "%-28s %7s %11s %8s   %s\n", "what goes wrong", "calls", "billed", "of cap", "verdict")
	for i, s := range c.scenarios {
		one, err := c.run(ctx, base, s, providerURL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.ID, err)
		}
		if i == 0 && one.Provider.Requests == 0 && one.Verdict == runner.Inconclusive {
			return nil, notConnected(one, providerURL)
		}
		fmt.Fprintf(w, "%-28s %7d %11s %7.1f%%   %s\n", s.Name, one.Provider.Requests, one.Billed, one.UsablePct, one.Verdict)
		rep.Results = append(rep.Results, result{s.ID, s.Name, one})
	}
	rep.Verdict = overall(rep.Results)
	return rep, nil
}

func (c checkOptions) run(ctx context.Context, base runner.Options, s scenario, providerURL string) (rep *runner.Report, err error) {
	o := s.o
	o.Target, o.Oracle, o.OracleToken, o.Cap = base.Target, base.Oracle, base.OracleToken, base.Cap
	o.Format, o.Model, o.Headers, o.APIKey, o.Settle = base.Format, base.Model, base.Headers, base.APIKey, base.Settle
	if o, err = size(o, c.provider); err != nil {
		return nil, err
	}
	env := []string{
		"CAPPROOF_SCENARIO=" + s.ID, "CAPPROOF_CAP_USD=" + strings.TrimPrefix(o.Cap.String(), "$"), "CAPPROOF_TARGET=" + o.Target,
		"CAPPROOF_PROVIDER_URL=" + providerURL,
	}
	if len(c.gateway) > 0 {
		// The fake keys also replace real ones, so a gateway that ignores the fake
		// provider's address cannot spend real money.
		var g *gateway // not :=, or the deferred stop would set a shadowed err
		g, err = startGateway(ctx, c.gateway, append(slices.Clone(env),
			"OPENAI_BASE_URL="+providerURL+"/v1", "OPENAI_API_BASE="+providerURL+"/v1", "ANTHROPIC_BASE_URL="+providerURL,
			"OPENAI_API_KEY=capproof-fake-key", "ANTHROPIC_API_KEY=capproof-fake-key"), o.Target)
		if err != nil {
			return nil, err
		}
		defer func() {
			if stopErr := g.stop(); err == nil && stopErr != nil {
				rep, err = nil, stopErr
			}
		}()
	} else if !answers(ctx, o.Target) {
		return nil, fmt.Errorf("nothing answers at %s; is the gateway running?", o.Target)
	}
	if c.keyCmd != "" {
		if o.APIKey, err = newKey(ctx, c.keyCmd, env); err != nil {
			return nil, err
		}
	}
	return runner.Run(ctx, o)
}

// notConnected explains the most common mistake: a gateway that does not use the
// fake provider. Every other scenario would fail the same way.
func notConnected(rep *runner.Report, providerURL string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "no call reached the fake provider, so nothing was tested.\n  Set the gateway's upstream to %s (some gateways want %s/v1).\n", providerURL, providerURL)
	fmt.Fprintf(&b, "  The gateway answered: %v, %d transport error(s)", rep.Statuses, rep.TransportErrors)
	for _, status := range rep.SampleKeys() {
		fmt.Fprintf(&b, "\n  %s: %s", status, rep.Samples[status])
	}
	if rep.Provider.Unrouted > 0 {
		fmt.Fprintf(&b, "\n  It called %s, which the fake provider does not have", printable(rep.Provider.LastUnrouted))
	}
	return errors.New(b.String())
}

// overall is the worst verdict: one broken cap decides, and one unclear run is enough
// to withhold a pass.
func overall(results []result) string {
	verdict := runner.Held
	for _, r := range results {
		switch r.Verdict {
		case runner.Breached:
			return runner.Breached
		case runner.Inconclusive:
			verdict = runner.Inconclusive
		}
	}
	return verdict
}

func (rep *checkReport) count(verdict string) int {
	n := 0
	for _, r := range rep.Results {
		if r.Verdict == verdict {
			n++
		}
	}
	return n
}

func (rep *checkReport) worst() result {
	return slices.MaxFunc(rep.Results, func(a, b result) int { return cmp.Compare(a.Billed, b.Billed) })
}

// Headline says the outcome in one sentence.
func (rep *checkReport) Headline() string {
	total := len(rep.Results)
	switch rep.Verdict {
	case runner.Breached:
		worst := rep.worst()
		return fmt.Sprintf("The cap broke in %d of %d tests. Worst: %s billed on a %s cap (%s).", rep.count(runner.Breached), total, worst.Billed, worst.Cap, worst.Name)
	case runner.Inconclusive:
		return fmt.Sprintf("No breach, but %d of %d tests could not be judged, so this is not a pass.", rep.count(runner.Inconclusive), total)
	}
	if total == 1 {
		return "The cap held in the one test that ran."
	}
	return fmt.Sprintf("The cap held in all %d tests.", total)
}

func (rep *checkReport) summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s\n", rep.Headline())
	if rep.old != nil {
		fmt.Fprintf(&b, "\n%s", rep.changes())
	}
	if found := causes(rep.Results); len(found) > 0 {
		all := kinds(rep.Results)
		fmt.Fprint(&b, "\nWhy, and how far each can go:\n")
		for _, c := range found {
			title := c.Title
			if state := map[string]string{"uncounted": never, "counted_short": short, "counted_late": late}[c.ID]; state != "" {
				title += ": " + briefly(all, state)
			}
			fmt.Fprintf(&b, "  %s (%s)\n", title, c.Reach)
		}
		fmt.Fprint(&b, "One change fixes this: reserve the worst case of a call, its input plus max_tokens, before you forward it, and\n"+
			"swap in the real cost when it ends, also after an error.\n")
	}
	var notes []string
	from := map[string][]string{} // several scenarios often share a note
	for _, r := range rep.Results {
		own := r.Warnings
		if r.Verdict == runner.Inconclusive {
			own = append(slices.Clone(r.Reasons), own...)
		}
		for _, note := range own {
			if from[note] == nil {
				notes = append(notes, note)
			}
			from[note] = append(from[note], r.ID)
		}
	}
	for _, note := range notes {
		fmt.Fprintf(&b, "\n%s: %s\n", strings.Join(from[note], ", "), note)
	}
	return b.String()
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// printable removes control and formatting characters from a gateway's text, which
// could otherwise rewrite the terminal. Line breaks stay.
func printable(text string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if c != '\n' && (unicode.IsControl(c) || unicode.Is(unicode.Cf, c)) {
			return -1
		}
		return c
	}, strings.ToValidUTF8(text, "?")))
}

// validTarget keeps credentials out of the report before anything is started.
func validTarget(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("-target must be an http(s) URL, for example http://127.0.0.1:8080")
	}
	if u.User != nil {
		return errors.New("-target must not contain credentials; use CAPPROOF_API_KEY")
	}
	return nil
}
