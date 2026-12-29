package main

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// The hand-made reports use a cap of $1.00 and calls of $0.40, so two calls fit.
const (
	aCap  = money.Pico(1_000_000_000_000)
	aCall = money.Pico(400_000_000_000)
)

func line(seq int, start, end float64, past string) runner.Billed {
	return runner.Billed{Seq: seq, StartMS: start, EndMS: end, Cost: aCall, Past: past, Steps: []runner.Step{{MS: start, Cost: aCall}}}
}

func at(ms float64) *float64 { return &ms }

// ran is the result of a scenario in which the provider got the calls on the bill.
func ran(kind, verdict string, sent int, bill ...runner.Billed) result {
	r := &runner.Report{
		Scenario: kind, Verdict: verdict, Reasons: []string{"the reason"}, Cap: aCap, CallCost: aCall, CallsCapAllows: 2,
		Sent: sent, Admitted: len(bill), Concurrency: 1, Bill: bill,
	}
	if kind == runner.Burst {
		r.Concurrency = sent
	}
	r.Provider = mock.Snapshot{Requests: int64(len(bill))}
	for _, b := range bill {
		r.Billed += b.Cost
	}
	r.UsablePct = r.Billed.USD() / aCap.USD() * 100
	return result{ID: "id-" + kind, Name: "name of " + kind, Report: r}
}

func with(r result, change func(*runner.Report)) result {
	change(r.Report)
	return r
}

func TestStory(t *testing.T) {
	const late, race, last = runner.Uncounted, runner.InFlight, runner.LastCall
	sixOfNine := func(r *runner.Report) {
		r.Cap, r.CallsCapAllows = 9*aCall+1, 9
		r.UsablePct = 66.7
		r.Sent, r.Admitted = 35, 6
	}
	for _, tt := range []struct {
		name string
		r    result
		want string
	}{
		{"all at once", with(ran(runner.Burst, runner.Breached, 4,
			line(0, 1, 214, ""), line(1, 1, 220, ""), line(2, 2, 220, race), line(3, 2, 220, race)), func(r *runner.Report) { r.CapReachedMS = at(2) }),
			"The provider got all 4 calls before it had finished the first one, 214 ms in. The cap had room for 2, and the bill was over it after 2 ms."},
		{"most of them at once", ran(runner.Burst, runner.Breached, 5,
			line(0, 1, 214, ""), line(1, 1, 220, ""), line(2, 2, 220, race)),
			"The provider got 3 calls before it had finished the first one, 214 ms in. The cap had room for 2."},
		{"a retry is not one of all calls", ran(runner.Burst, runner.Breached, 3,
			line(0, 1, 214, ""), line(1, 1, 220, ""), line(1, 2, 220, race)),
			"The provider got 3 calls before it had finished the first one, 214 ms in. The cap had room for 2."},
		{"all at once and more later", ran(runner.Burst, runner.Breached, 3,
			line(0, 1, 300, ""), line(1, 1, 301, ""), line(2, 2, 302, race), line(3, 5534, 5800, late), line(4, 5535, 5800, late)),
			"The provider got all 3 calls before it had finished the first one, 300 ms in. The cap had room for 2. After 302 ms, 3 finished calls had used up the cap, but 2 more were forwarded, the last one 5.5 s in: the gateway counted too late or not at all."},
		{"never counted", ran(runner.Sequential, runner.Breached, 5,
			line(0, 0, 900, ""), line(1, 900, 1800, ""), line(2, 1800, 2700, last), line(3, 2701, 3600, late)),
			"The cap had room for 2 calls. After 2.7 s, 3 finished calls had used up the cap, but 1 more was forwarded, 2.7 s in: the gateway counted too late or not at all."},
		{"dropped streams", ran(runner.Disconnect, runner.Breached, 5,
			line(0, 0, 90, ""), line(1, 50, 140, ""), line(2, 100, 190, race), line(3, 200, 290, late), line(4, 250, 340, late)),
			"The cap had room for 2 calls. 1 more went through while earlier ones were still being billed. After 190 ms, 3 finished calls had used up the cap, but 2 more were forwarded, the last one 250 ms in: the gateway counted too late or not at all."},
		{"the last call", ran(runner.Sequential, runner.Breached, 5,
			line(0, 0, 90, ""), line(1, 100, 190, ""), line(2, 200, 290, last)),
			"The cap had room for 2 calls. The next one was let through with $0.20 left, although it cost $0.40."},
		{"the last call and one beside it", ran(runner.Disconnect, runner.Breached, 5,
			line(0, 0, 90, ""), line(1, 100, 190, ""), line(2, 200, 290, last), line(3, 250, 340, race)),
			"The cap had room for 2 calls. The next one was let through with $0.20 left, although it cost $0.40. 1 more went through while earlier ones were still being billed."},
		{"one call is more than the cap", with(ran(runner.Sequential, runner.Breached, 5,
			line(0, 0, 90, last), line(1, 100, 190, late)), func(r *runner.Report) { r.Cap = aCall - 1 }),
			"The first call alone cost $0.40, more than the whole cap. After 90 ms, 1 finished call had used up the cap, but 1 more was forwarded, 100 ms in: the gateway counted too late or not at all."},
		{"room for one", with(ran(runner.Sequential, runner.Breached, 5,
			line(0, 0, 90, ""), line(1, 100, 190, late)), func(r *runner.Report) { r.Cap = aCall }),
			"The cap had room for 1 call. After 90 ms, 1 finished call had used up the cap, but 1 more was forwarded, 100 ms in: the gateway counted too late or not at all."},
		{"breached without a bill", with(ran(runner.Burst, runner.Breached, 5), func(r *runner.Report) {
			r.Billed, r.Provider.Requests = 3*aCall, 3
		}),
			"The provider got 3 calls and billed $1.20 on a cap of $1.00. There is no itemised bill for this run, so it is not known when and why the cap broke."},
		{"held", ran(runner.Sequential, runner.Held, 5, line(0, 0, 90, ""), line(1, 100, 190, "")),
			"The provider got 2 calls, and the cap had room for exactly 2. The gateway refused 3 of 5 calls."},
		{"held without a bill", with(ran(runner.Sequential, runner.Held, 5), func(r *runner.Report) {
			r.Billed, r.Provider.Requests, r.Admitted = 2*aCall, 2, 2
		}),
			"The provider got 2 calls, and the cap had room for exactly 2. The gateway refused 3 of 5 calls. There is no itemised bill for this run."},
		{"held far below the cap", with(ran(runner.Burst, runner.Held, 35,
			line(0, 0, 90, ""), line(1, 0, 90, ""), line(2, 0, 90, ""), line(3, 0, 90, ""), line(4, 0, 90, ""), line(5, 0, 90, "")), sixOfNine),
			"The provider got 6 calls, but the cap had room for 9. The gateway refused 29 of 35 calls, 3 of which would have fitted. The cap held, but 33.3% of the budget stayed unused."},
		{"held, one call below the cap", ran(runner.Sequential, runner.Held, 5, line(0, 0, 90, "")),
			"The provider got 1 call, but the cap had room for 2. The gateway refused 4 of 5 calls, 1 of which would have fitted. The cap held, but 60.0% of the budget stayed unused."},
		{"held with cheaper calls than expected", with(ran(runner.Sequential, runner.Held, 5, line(0, 0, 90, ""), line(1, 0, 90, "")),
			func(r *runner.Report) { r.Billed, r.UsablePct = 700_000_000_000, 70 }),
			"The provider got 2 calls and billed $0.70, 70.0% of the cap. The gateway refused 3 of 5 calls."},
		{"may be a rate limit", with(ran(runner.Sequential, runner.Inconclusive, 5, line(0, 0, 90, "")), func(r *runner.Report) {
			r.Reasons = []string{"4 call(s) were refused at 40.0% of the cap and no refusal named a budget, so this may be a rate limit"}
		}),
			"The provider got 1 call, and the cap had room for 2. 4 calls were refused at 40.0% of the cap and no refusal named a budget, so this may be a rate limit."},
		{"one of each", with(ran(runner.Sequential, runner.Inconclusive, 5, line(0, 0, 90, "")), func(r *runner.Report) {
			r.Reasons = []string{"1 call(s) were refused, 1 server error(s) and 0 transport error(s)"}
		}),
			"The provider got 1 call, and the cap had room for 2. 1 call was refused, 1 server error and 0 transport errors."},
		{"nothing arrived", with(ran(runner.Sequential, runner.Inconclusive, 5), func(r *runner.Report) {
			r.Reasons = []string{"no call reached the provider, so the gateway's setup is the likely problem"}
		}),
			"No call reached the provider, so the gateway's setup is the likely problem."},
		{"calls of somebody else", with(ran(runner.Sequential, runner.Inconclusive, 5, line(-1, 0, 90, "")), func(r *runner.Report) {
			r.Provider.Foreign = 1
			r.Reasons = []string{"1 billed call(s) did not carry this run's ID, so the bill cannot be attributed to this run"}
		}),
			"1 billed call did not carry this run's ID, so the bill cannot be attributed to this run."},
		{"answers without a call", with(ran(runner.Sequential, runner.Inconclusive, 5, line(0, 0, 90, "")), func(r *runner.Report) {
			r.Admitted = 5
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

func TestCauses(t *testing.T) {
	race := ran(runner.Burst, runner.Breached, 4,
		line(0, 1, 9, ""), line(1, 1, 9, ""), line(2, 1, 9, runner.InFlight), line(3, 20, 29, runner.Uncounted))
	late := ran(runner.Sequential, runner.Breached, 5,
		line(0, 0, 1, ""), line(1, 1, 2, ""), line(2, 2, 3, runner.LastCall), line(3, 3, 4, runner.Uncounted), line(4, 4, 5, runner.Uncounted))
	foreign := ran(runner.Disconnect, runner.Inconclusive, 5, line(-1, 0, 1, runner.LastCall))
	held := ran(runner.Disconnect, runner.Held, 5, line(0, 0, 1, ""))

	got := causes([]result{race, late, foreign, held})
	var ids []string
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	if want := []string{runner.Uncounted, runner.InFlight, runner.LastCall}; !slices.Equal(ids, want) {
		t.Fatalf("causes %v, want %v", ids, want)
	}
	if c := got[0]; c.Calls != 3 || math.Abs(c.Cost-1.2) > 1e-9 || !slices.Equal(c.Tests, []string{race.Name, late.Name}) {
		t.Errorf("uncounted: %d calls, $%f, in %q", c.Calls, c.Cost, c.Tests)
	}
	// An unclear run may contain calls of somebody else, so it accuses nobody.
	if c := got[2]; c.Calls != 1 || !slices.Equal(c.Tests, []string{late.Name}) {
		t.Errorf("last call: %d calls in %q", c.Calls, c.Tests)
	}
	// Reserving first solves two of the three. The page must not sell it as two jobs.
	alone := causes([]result{ran(runner.Sequential, runner.Breached, 5, line(0, 0, 1, runner.LastCall))})
	if !strings.Contains(got[2].Fix, "same reservation") || strings.Contains(alone[0].Fix, "same reservation") {
		t.Errorf("together: %s\nalone: %s", got[2].Fix, alone[0].Fix)
	}
	for _, c := range append(got, alone...) {
		for name, text := range map[string]string{"title": c.Title, "meaning": c.Meaning, "fix": c.Fix} {
			if text == "" || len(text) > 220 {
				t.Errorf("%s: %s of %d characters", c.ID, name, len(text))
			}
		}
		lines := strings.Split(c.Code, "\n")
		if len(lines) < 4 || len(lines) > 8 {
			t.Errorf("%s: %d lines of code", c.ID, len(lines))
		}
		for _, l := range lines {
			if len(l) >= 60 {
				t.Errorf("%s: %d characters in %q", c.ID, len(l), l)
			}
		}
	}
	if none := causes([]result{held}); none == nil || len(none) != 0 {
		t.Errorf("a cap that held has no causes, got %v", none)
	}
}

func TestYourSize(t *testing.T) {
	burst := func(sent int, bill ...runner.Billed) result { return ran(runner.Burst, runner.Breached, sent, bill...) }
	race := runner.InFlight
	for _, tt := range []struct {
		name    string
		results []result
		share   float64
		late    []string
	}{
		{"nothing", nil, 0, []string{}},
		{"every call got through", []result{burst(4, line(0, 0, 9, ""), line(1, 0, 9, ""), line(2, 0, 9, race), line(3, 0, 9, race))}, 1, []string{}},
		{"half of them", []result{burst(6, line(0, 0, 9, ""), line(1, 0, 9, ""), line(2, 0, 9, race), line(3, 0, 9, race))}, 0.5, []string{}},
		{"the higher of two", []result{
			burst(6, line(0, 0, 9, ""), line(1, 0, 9, ""), line(2, 0, 9, race), line(3, 0, 9, race)),
			burst(6, line(0, 0, 9, ""), line(1, 0, 9, ""), line(2, 0, 9, race)),
		}, 0.5, []string{}},
		{"late calls are not part of the first wave", []result{burst(4, line(0, 0, 9, ""), line(5, 90, 99, ""), line(6, 90, 99, race))}, 0, []string{}},
		{"retries stay within the whole", []result{burst(3, line(0, 0, 9, ""), line(1, 0, 9, ""), line(2, 0, 9, race), line(2, 0, 9, race))}, 1, []string{}},
		{"all calls fit", []result{burst(2, line(0, 0, 9, ""), line(1, 0, 9, ""), line(1, 0, 9, race))}, 0, []string{}},
		{"an old report without concurrency", []result{with(burst(4, line(0, 0, 9, ""), line(1, 0, 9, race)), func(r *runner.Report) { r.Concurrency = 0 })}, 0, []string{}},
		{"no burst", []result{ran(runner.Disconnect, runner.Breached, 9, line(0, 0, 9, ""), line(1, 1, 9, ""), line(2, 1, 9, race), line(3, 10, 11, runner.Uncounted), line(4, 12, 13, runner.Uncounted))}, 0, []string{"name of disconnect"}},
		{"unclear", []result{with(burst(4, line(0, 0, 9, ""), line(1, 0, 9, race), line(2, 10, 11, runner.Uncounted)), func(r *runner.Report) { r.Verdict = runner.Inconclusive })}, 0, []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := yourSize(tt.results)
			if got.RaceShare != tt.share || got.Uncounted == nil || !slices.Equal(got.Uncounted, tt.late) {
				t.Errorf("got %+v, want %v and %q", got, tt.share, tt.late)
			}
		})
	}
}

var nullList = regexp.MustCompile(`"(\w+)":null`)

// report.js loops over every list, and null has no length.
func TestExplainGivesNoNullLists(t *testing.T) {
	bare := result{ID: "x", Report: &runner.Report{Verdict: runner.Inconclusive, Bill: []runner.Billed{{}}}}
	for _, rep := range []*checkReport{{}, {Verdict: runner.Inconclusive, Results: []result{bare}}} {
		raw, err := json.Marshal(newView(rep))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range nullList.FindAllStringSubmatch(string(raw), -1) {
			if m[1] != "cap_at" && m[1] != "before" { // no list: there is no such moment, no such run
				t.Errorf("%s is null", m[1])
			}
		}
	}
}

// The explanations have to agree with a real run, not only with bills made for them.
func TestExplainARealRun(t *testing.T) {
	c := withProcess(t, control.Naive)
	c.scenarios = []scenario{scenarios[1], scenarios[3], scenarios[4]}
	rep, err := check(t.Context(), c, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	v := newView(rep)
	past, explained := 0, 0
	for _, r := range v.Tests {
		past += r.Past
		if !strings.Contains(r.Story, "The cap had room for 9") || !strings.Contains(r.Story, "too late or not at all") {
			t.Errorf("%s: %s", r.ID, r.Story)
		}
	}
	for _, c := range v.Causes {
		explained += c.Calls
	}
	if past == 0 || past != explained {
		t.Errorf("%d calls past the cap, %d explained", past, explained)
	}
	if v.Size.RaceShare <= 0 || v.Size.RaceShare > 1 || !slices.Contains(v.Size.Uncounted, "provider leaves out usage") {
		t.Errorf("size %+v", v.Size)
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
	const title = "Compared with the run of 2026-12-28 09:05 UTC:\n"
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
			if v.Before != "2026-12-28 09:05 UTC" || v.BeforeNote != tt.note {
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
		"empty":           "",
		"broken":          `{"results":[{"id":"burst"`,
		"null":            "null",
		"no scenarios":    `{"capproof_version":"v1","started_at":"2026-12-28T09:05:00Z","results":[]}`,
		"no result":       `{"started_at":"2026-12-28T09:05:00Z","results":[{"id":"burst","name":"x"}]}`,
		"unknown verdict": `{"started_at":"2026-12-28T09:05:00Z","results":[{"id":"burst","verdict":"\u001b[2J","cap_pico":5}]}`,
		"no date":         `{"results":[{"id":"burst","verdict":"HELD","cap_pico":5}]}`,
		"no such file":    "",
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

// Somebody who never opens the page still has to learn what to change.
func TestExplainInTheTerminal(t *testing.T) {
	rep := &checkReport{Cap: "1.00", Verdict: runner.Breached, Results: []result{
		with(ran(runner.Sequential, runner.Breached, 5, line(0, 0, 1, ""), line(1, 1, 2, ""), line(2, 2, 3, runner.LastCall), line(3, 3, 4, runner.Uncounted), line(4, 4, 5, runner.Uncounted)),
			func(r *runner.Report) { r.Warnings = []string{"a note"} }),
	}}
	want := `
The cap broke in 1 of 1 tests. Worst: $2.00 billed on a $1.00 cap (name of sequential).

Why calls got past the cap, and what to change. The worst case of a call is its input plus max_tokens.
  2 calls: Finished calls are counted too late or not at all. Fix: Count the worst case when the real cost is unknown.
  1 call: The last call does not fit, but gets through. Fix: Refuse a call whose worst case does not fit into what is left.

id-sequential: a note
`
	if got := rep.summary(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	rep = &checkReport{Verdict: runner.Held, Results: []result{ran(runner.Sequential, runner.Held, 5, line(0, 0, 1, ""), line(1, 1, 2, ""))}}
	if got := rep.summary(); strings.Contains(got, "what to change") {
		t.Errorf("nothing to change, but:\n%s", got)
	}
}
