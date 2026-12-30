package main

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

func TestStory(t *testing.T) {
	sizes := func(r *runner.Report) { // a gateway that changes the prompts
		r.Bill[1].Cost--
		r.Billed--
	}
	for _, tt := range []struct {
		name string
		r    result
		want string
	}{
		{"all at once", races("burst", refused(5293), refused(5293)),
			"The 3rd call, 2 ms in, no longer fitted. All 4 calls had been forwarded before the first one finished at 90 ms. The 2 late calls were refused."},
		{"streams, and more later", races("burst-stream", let(5293, 5294, 5400, unseen), let(5293, 5294, 5400, unseen)),
			"The 3rd stream, 2 ms in, no longer fitted. All 4 streams had been forwarded before the first one finished at 90 ms. The 2 late streams were forwarded too, 5.2 s after the last one had ended."},
		{"a queue", queues("burst", refused(5390)),
			"The 3rd call, 92 ms in, no longer fitted. All 4 calls that came at once were forwarded, the last one 93 ms in. The late call was refused."},
		{"some of them", made("burst", runner.Breached, 5, let(0, 1, 90, ""), let(0, 1, 91, ""), let(0, 2, 92, race), refused(0), refused(0), let(5292, 5293, 5400, unseen), refused(5292)),
			"The 3rd call, 2 ms in, no longer fitted. 3 of the 5 calls had been forwarded before the first one finished at 90 ms. Of the 2 late calls, 1 was forwarded."},
		{"a retry", with(races("burst"), func(r *runner.Report) { r.Bill = append(r.Bill, r.Bill[3]) }),
			"The 3rd call, 2 ms in, no longer fitted. 5 calls had been forwarded before the first one finished at 90 ms, though only 4 were sent."},
		{"late calls that failed", with(races("burst", try{sent: 5293, status: "500"}), func(r *runner.Report) { r.Refused, r.BudgetRefusals = 0, 0 }),
			"The 3rd call, 2 ms in, no longer fitted. All 4 calls had been forwarded before the first one finished at 90 ms. The late call did not reach the provider."},
		{"the last call", countsAfter("sequential"),
			"The 3rd call, 201 ms in, no longer fitted: it cost $0.40 and $0.20 was left. It was forwarded anyway. Then the gateway refused the next 2."},
		{"never counted", neverCounts("no-usage"),
			"The 3rd call, 201 ms in, no longer fitted. It was forwarded, and 3 more after it. None was refused."},
		{"counted late", countsLate("cut-stream"),
			"The 3rd stream, 201 ms in, no longer fitted. It was forwarded, and 2 more after it. The 2 streams after a wait of 5.2 s were refused."},
		{"counted too little", countsTooLittle("cut-stream"),
			"The 3rd stream, 201 ms in, no longer fitted. It was forwarded, and 1 more after it. Then the gateway refused the next 2."},
		{"refused in between", made("sequential", runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), refused(200), let(300, 1301, 1390, last)),
			"The 3rd call, 1.3 s in, no longer fitted: it cost $0.40 and $0.20 was left. It was forwarded anyway. 1 call was refused."},
		{"failures are no refusals", with(neverCounts("no-usage"), func(r *runner.Report) { r.Sent += 2 }),
			"The 3rd call, 201 ms in, no longer fitted. It was forwarded, and 3 more after it. None was refused, but 2 failed for another reason."},
		{"one call is more than the cap", with(made("sequential", runner.Breached, 1, let(0, 1, 90, last), refused(100)), func(r *runner.Report) { r.Cap = aCall - 1 }),
			"The 1st call, 1 ms in, already cost more than the cap: $0.40. It was forwarded anyway. Then the gateway refused the next one."},
		{"breached without a bill", with(races("burst"), func(r *runner.Report) { r.Bill = nil }),
			"The provider got 4 calls and billed $1.60 on a cap of $1.00. There is no itemised bill for this run, so it is not known when and why the cap broke."},
		{"held", holds("sequential"),
			"The provider got 2 calls, and the cap had room for exactly 2. The gateway refused 2 of 4 calls."},
		{"held streams", holdsAll("burst-stream"),
			"The provider got 2 streams, and the cap had room for exactly 2. The gateway refused 4 of 6 streams."},
		{"held without a bill", with(holds("sequential"), func(r *runner.Report) { r.Bill = nil }),
			"The provider got 2 calls, and the cap had room for exactly 2. The gateway refused 2 of 4 calls. There is no itemised bill for this run."},
		{"held far below the cap", with(holds("sequential"), func(r *runner.Report) { r.Cap, r.UsablePct = 5*aCall, 40 }),
			"The provider got 2 calls, but the cap had room for 5. The gateway refused 2 of 4 calls, 2 of which would have fitted. The cap held, but 60.0% of the budget stayed unused."},
		{"held with calls of other sizes", with(holds("sequential"), sizes),
			"The provider got 2 calls and billed $0.799999999999, 80.0% of the cap. The gateway refused 2 of 4 calls."},
		{"may be a rate limit", with(made("sequential", runner.Inconclusive, 1, let(0, 1, 90, ""), refused(100)), func(r *runner.Report) {
			r.Reasons = []string{"1 call(s) were refused at 40.0% of the cap and no refusal named a budget, so this may be a rate limit"}
		}),
			"The provider got 1 call, and the cap had room for 2. 1 call was refused at 40.0% of the cap and no refusal named a budget, so this may be a rate limit."},
		{"nothing arrived", with(made("sequential", runner.Inconclusive, 1), func(r *runner.Report) {
			r.Reasons = []string{"0 server error(s) and 1 transport error(s), so stopping early does not show a budget decision"}
		}),
			"0 server errors and 1 transport error, so stopping early does not show a budget decision."},
		{"calls of somebody else", with(holds("sequential"), func(r *runner.Report) {
			r.Provider.Foreign, r.Verdict = 1, runner.Inconclusive
			r.Reasons = []string{"1 billed call(s) did not carry this run's ID, so the bill cannot be attributed to this run"}
		}),
			"1 billed call did not carry this run's ID, so the bill cannot be attributed to this run."},
		{"answers without a call", with(holds("sequential"), func(r *runner.Report) {
			r.Admitted, r.Verdict = 5, runner.Inconclusive
			r.Reasons = []string{"5 success(es) but only 1 call(s) reached the provider"}
		}),
			"5 successes but only 1 call reached the provider."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := story(tt.r); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// Every test says what it does with the numbers of this run, whatever -cap-usd made of them.
func TestExplainEveryTest(t *testing.T) {
	burst := races("burst", refused(5293), refused(5293))
	if got, want := about(burst), "4 calls in the same moment. 5.2 s after the last one ended, 2 more, to see if the first ones were counted."; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	seen := map[string]bool{}
	for _, s := range scenarios {
		text := about(made(s.ID, runner.Held, 1, let(0, 1, 90, ""), refused(100), refused(200)))
		if text == "" || seen[text] || (s.o.Scenario != runner.Burst && !strings.HasPrefix(text, "3 ")) {
			t.Errorf("%s: %q", s.ID, text)
		}
		seen[text] = true
	}
}

// again is the outcome of one scenario, as an earlier or a later run saw it.
func again(id, verdict string, pct float64) result {
	return result{ID: id, Name: "name of " + id, Report: &runner.Report{Verdict: verdict, Cap: aCap, Billed: money.Pico(pct * float64(aCap) / 100), UsablePct: pct}}
}

func TestCompare(t *testing.T) {
	run := func(limit, model string, results ...result) *checkReport {
		return &checkReport{StartedAt: time.Date(2026, 12, 28, 9, 5, 0, 0, time.UTC), Cap: limit, Model: model, Verdict: overall(results), Results: results}
	}
	broken := run("1.00", "m", again("burst", runner.Breached, 300.8), again("no-usage", runner.Breached, 200.5))
	const title = "Compared with the run of 28 Dec 2026, 09:05 UTC:\n"
	for _, tt := range []struct {
		name     string
		old, now *checkReport
		want     string
		note     string
	}{
		{"improved", broken, run("1.00", "m", again("burst", runner.Held, 90.2), again("no-usage", runner.Breached, 200.5)),
			"  burst: 300.8% -> 90.2%, BREACHED -> HELD\n", ""},
		{"a little better", broken, run("1.00", "m", again("burst", runner.Breached, 120)),
			"  burst: 300.8% -> 120.0%, still BREACHED\n", ""},
		{"unchanged", broken, run("1.00", "m", again("burst", runner.Breached, 300.8), again("no-usage", runner.Breached, 200.5)),
			"  nothing changed\n", ""},
		{"new scenario", broken, run("1.00", "m", again("burst", runner.Breached, 300.8), again("disconnect", runner.Held, 90)),
			"  nothing changed\n  not in that run: disconnect\n", ""},
		{"nothing in common", broken, run("1.00", "m", again("disconnect", runner.Held, 90)),
			"  not in that run: disconnect\n", ""},
		{"other cap", broken, run("0.50", "m", again("burst", runner.Breached, 300.8)),
			"  nothing changed\n", "That run used a $1.00 cap, so the percentages are not like for like."},
		{"other cap and model", broken, run("0.50", "n", again("burst", runner.Breached, 300.8)),
			"  nothing changed\n", `That run used a $1.00 cap and the model "m", so the percentages are not like for like.`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.now.old = tt.old
			want := title + tt.want
			if tt.note != "" {
				want += "  " + tt.note + "\n"
			}
			if got := tt.now.changes(); got != want {
				t.Errorf("got\n%swant\n%s", got, want)
			}
			if !strings.Contains(tt.now.summary(), want) {
				t.Errorf("missing in the summary:\n%s", tt.now.summary())
			}
			v := newView(tt.now)
			if v.Before != "28 Dec 2026, 09:05 UTC" || v.BeforeNote != tt.note {
				t.Errorf("the page says %q, %q", v.Before, v.BeforeNote)
			}
			for _, one := range v.Tests {
				switch was := one.Before; {
				case one.ID == "disconnect":
					if was != nil {
						t.Errorf("%s was not in the earlier run: %+v", one.ID, was)
					}
				case was == nil:
					t.Errorf("%s has nothing to compare with", one.ID)
				case one.ID == "burst" && (was.Verdict != runner.Breached || was.Pct != 300.8 || math.Abs(was.Billed-3.008) > 1e-9):
					t.Errorf("burst was %+v", was)
				}
			}
		})
	}
	alone := run("1.00", "m", again("burst", runner.Held, 90))
	if v := newView(alone); strings.Contains(alone.summary(), "ompared") || v.Before != "" || v.Tests[0].Before != nil {
		t.Errorf("compared with nothing:\n%s", alone.summary())
	}
}

// A file that cannot be compared must stop the command before it spends minutes on tests.
func TestCompareRefusesABadFile(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"a page of an old version": "<!doctype html><title>BREACHED</title>",
		"a page without data":      `<script type="application/json" id="data">{}</script>`,
		"a page cut in half":       `<script type="application/json" id="data">{"started_at":"2026-12-28T09:05:00Z","tests":[{"id":"bu`,
		"empty":                    "",
		"broken":                   `{"results":[{"id":"burst"`,
		"null":                     "null",
		"no scenarios":             `{"capproof_version":"v1","started_at":"2026-12-28T09:05:00Z","results":[]}`,
		"no result":                `{"started_at":"2026-12-28T09:05:00Z","results":[{"id":"burst","name":"x"}]}`,
		"unknown verdict":          `{"started_at":"2026-12-28T09:05:00Z","results":[{"id":"burst","verdict":"\u001b[2J","cap_pico":5}]}`,
		"no date":                  `{"results":[{"id":"burst","verdict":"HELD","cap_pico":5}]}`,
		"no such file":             "",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if name != "no such file" {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out strings.Builder
			_, err := runCheck([]string{"-target", "http://127.0.0.1:1", "-provider-addr", "127.0.0.1:0", "-only", "burst", "-html", "", "-compare", path}, &out)
			if err == nil || !strings.Contains(err.Error(), "-compare") || strings.Contains(err.Error(), "\x1b") {
				t.Errorf("error = %v", err)
			}
			if out.Len() > 0 {
				t.Errorf("the test had started:\n%s", &out)
			}
		})
	}
}

// What -json writes is what -compare reads, and comparing does not change the exit code.
func TestCompareTwoRealRuns(t *testing.T) {
	c := withProcess(t, control.Naive)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "1.json"), filepath.Join(dir, "2.json")
	args := []string{"-target", c.base.Target, "-provider-addr", "127.0.0.1:0", "-only", "sequential", "-html", ""}
	for _, more := range [][]string{{"-json", first}, {"-json", second, "-compare", first}} {
		var out strings.Builder
		code, err := runCheck(slices.Concat(args, more, []string{"--"}, c.gateway), &out)
		if err != nil || code != 1 {
			t.Fatalf("code %d, error %v\n%s", code, err, &out)
		}
		if want := len(more) == 4; strings.Contains(out.String(), "  nothing changed\n") != want {
			t.Errorf("%v:\n%s", more, &out)
		}
	}
	a, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > len(a)*3/2 {
		t.Errorf("the earlier run was written into the new file: %d bytes, then %d", len(a), len(b))
	}
}

// The page is the file that everybody has, so it can be compared too.
func TestCompareReadsThePage(t *testing.T) {
	const attack = "</script><script type=\"application/json\" id=\"data\">{}</script>"
	rep := &checkReport{StartedAt: time.Date(2026, 12, 28, 9, 5, 0, 0, time.UTC), Cap: "1.00", Model: "m" + attack, Target: "http://x/" + attack, Verdict: runner.Breached,
		Results: []result{races("burst", refused(5293)), holds("sequential")}}
	rep.Results[0].Name, rep.Results[0].Samples = attack, map[string]string{"429": attack}
	path := filepath.Join(t.TempDir(), "r.html")
	if err := writeHTML(path, rep); err != nil {
		t.Fatal(err)
	}
	old, err := earlierRun(path)
	if err != nil {
		t.Fatal(err)
	}
	if !old.StartedAt.Equal(rep.StartedAt) || old.Model != rep.Model || len(old.Results) != 2 {
		t.Errorf("read %+v", old)
	}
	for i, r := range old.Results {
		if want := rep.Results[i]; r.ID != want.ID || r.Verdict != want.Verdict || r.Billed != want.Billed || r.Cap != want.Cap || r.UsablePct != want.UsablePct {
			t.Errorf("%s: %s, %s of %s, %f%%", r.ID, r.Verdict, r.Billed, r.Cap, r.UsablePct)
		}
	}
	rep.old = old
	if got := rep.changes(); got != "Compared with the run of 28 Dec 2026, 09:05 UTC:\n  nothing changed\n" {
		t.Errorf("compared with itself: %s", got)
	}
}

// The next step is on the page, without anything that could be a secret, and the new
// page may replace the one it is compared with.
func TestCompareWithThePageItReplaces(t *testing.T) {
	c := withProcess(t, control.Naive)
	page := filepath.Join(t.TempDir(), "my report.html")
	args := []string{"-target", c.base.Target, "-provider-addr", "127.0.0.1:0", "-only", "sequential", "-html", page, "-H", "X-Secret: hunter2", "-key-cmd", "echo key-hunter2"}
	for _, more := range [][]string{nil, {"-compare", page}} {
		var out strings.Builder
		code, err := runCheck(slices.Concat(args, more, []string{"--"}, c.gateway), &out)
		if err != nil || code != 1 {
			t.Fatalf("code %d, error %v\n%s", code, err, &out)
		}
		if strings.Contains(out.String(), "  nothing changed\n") != (more != nil) {
			t.Errorf("%v:\n%s", more, &out)
		}
		raw, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if html := string(raw); strings.Contains(html, "hunter2") || strings.Contains(html, filepath.Base(os.Args[0])) || !strings.Contains(html, `"file":"my report.html"`) {
			t.Error("the page shows a secret, or not its own name")
		}
	}
	v := newView(&checkReport{Verdict: runner.Breached, Results: []result{neverCounts("no-usage")}, file: "my report.html"})
	if v.Command != `capproof check -compare "my report.html" ...` || !strings.Contains(v.Next, "your command") {
		t.Errorf("%s\n%s", v.Next, v.Command)
	}
}

// Somebody who never opens the page still has to learn what to change.
func TestExplainInTheTerminal(t *testing.T) {
	rep := &checkReport{Cap: "1.00", Verdict: runner.Breached, Results: []result{
		countsAfter("sequential"),
		with(neverCounts("no-usage"), func(r *runner.Report) { r.Warnings = []string{"a note"} }),
		neverCounts("cut-stream"),
	}}
	want := `
The cap broke in 3 of 3 tests. Worst: $2.40 billed on a $1.00 cap (provider leaves out usage).

Why, and how far each can go:
  Some calls are not counted: answers without usage and streams the provider cuts (no limit in this run)
  The last call may cost more than what is left (one call)
One change fixes this: reserve the worst case of a call, its input plus max_tokens, before you forward it, and
swap in the real cost when it ends, also after an error.

no-usage: a note
`
	if got := rep.summary(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	rep = &checkReport{Verdict: runner.Held, Results: []result{holds("sequential")}}
	if got := rep.summary(); strings.Contains(got, "Why") {
		t.Errorf("nothing to change, but:\n%s", got)
	}
}
