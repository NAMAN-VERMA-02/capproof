package main

import (
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// The hand-made reports use a cap of $1.00 and calls of $0.40, so two calls fit.
const (
	aCap  = money.Pico(1_000_000_000_000)
	aCall = money.Pico(400_000_000_000)

	race   = runner.InFlight
	unseen = runner.Uncounted
	last   = runner.LastCall
)

// try is one call of a hand-made report: when the client sent it, and what became of it.
type try struct {
	sent       float64
	status     string
	start, end float64
	past       string
}

func let(sent, start, end float64, past string) try { return try{sent, "200", start, end, past} }
func refused(sent float64) try                      { return try{sent: sent, status: "429"} }

// made builds the report of a test. In a burst the first calls, as many as wave says,
// came at once. In other tests the calls after five seconds are the late ones.
func made(id, verdict string, wave int, tries ...try) result {
	s := scenarios[slices.IndexFunc(scenarios, func(s scenario) bool { return s.ID == id })]
	r := &runner.Report{
		Scenario: s.o.Scenario, Stream: s.o.Stream || s.o.Scenario == runner.Disconnect, Verdict: verdict, Reasons: []string{"the reason"},
		Cap: aCap, CallCost: aCall, CallsCapAllows: 2, Sent: len(tries), Concurrency: wave, Statuses: map[string]int{},
	}
	r.Provider.MaxInFlight = 1
	r.FirstWave = wave
	if r.Scenario != runner.Burst {
		r.FirstWave = 0
		for _, t := range tries {
			if t.sent < 5000 {
				r.FirstWave++
			}
		}
	}
	for i, t := range tries {
		r.Calls = append(r.Calls, runner.Call{Seq: i, SentMS: t.sent, EndMS: max(t.sent, t.end), Status: t.status})
		r.Statuses[t.status]++
		if t.status != "200" {
			r.Refused++
			r.BudgetRefusals++
			continue
		}
		for _, b := range r.Bill {
			if b.EndMS > t.start {
				r.Provider.MaxInFlight = 2
			}
		}
		r.Admitted++
		r.Billed += aCall
		r.Bill = append(r.Bill, runner.Billed{Seq: i, StartMS: t.start, EndMS: t.end, Cost: aCall, Past: t.past, Steps: []runner.Step{{MS: t.start, Cost: aCall}}})
	}
	r.Provider.Requests = int64(r.Admitted)
	r.UsablePct = r.Billed.USD() / aCap.USD() * 100
	return result{ID: s.ID, Name: s.Name, Report: r}
}

func with(r result, change func(*runner.Report)) result {
	change(r.Report)
	return r
}

func unnamed(r *runner.Report) { r.BudgetRefusals = 0 }

func pageOf(results ...result) *view {
	return newView(&checkReport{Cap: "1.00", Verdict: overall(results), Results: results})
}

// The tests of a few typical gateways. Every state of a kind has to come from what they
// let through and what they refused, and never from a guess.
var (
	// counts after the answer: lets one call too many through, then refuses
	countsAfter = func(id string) result {
		return made(id, runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), let(200, 201, 290, last), refused(300), refused(310))
	}
	neverCounts = func(id string) result {
		return made(id, runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), let(200, 201, 290, last), let(300, 301, 390, unseen), let(400, 401, 490, unseen), let(5690, 5691, 5790, unseen))
	}
	countsLate = func(id string) result {
		return made(id, runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), let(200, 201, 290, last), let(300, 301, 390, unseen), let(400, 401, 490, unseen), refused(5690), refused(5690))
	}
	countsTooLittle = func(id string) result {
		return made(id, runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), let(200, 201, 290, last), let(300, 301, 390, unseen), refused(400), refused(410))
	}
	holds = func(id string) result {
		return made(id, runner.Held, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), refused(200), refused(210))
	}
	// approves everything that comes at once
	races = func(id string, lateOnes ...try) result {
		return made(id, runner.Breached, 4, append([]try{let(0, 1, 90, ""), let(0, 1, 91, ""), let(0, 2, 92, race), let(0, 2, 93, race)}, lateOnes...)...)
	}
	// approves everything that comes at once, and forwards two at a time
	queues = func(id string, lateOnes ...try) result {
		return made(id, runner.Breached, 4, append([]try{let(0, 1, 90, ""), let(0, 1, 91, ""), let(0, 92, 180, race), let(0, 93, 190, race)}, lateOnes...)...)
	}
	holdsAll = func(id string) result {
		return made(id, runner.Held, 4, let(0, 1, 90, ""), let(0, 1, 91, ""), refused(0), refused(0), refused(5300), refused(5300))
	}
	// reserves for open calls, and forgets them when they end
	forgets = func(id string) result {
		return made(id, runner.Breached, 4, let(0, 1, 90, ""), let(0, 1, 91, ""), refused(0), refused(0), let(5300, 5301, 5400, last), let(5300, 5302, 5400, race))
	}
)

func TestKinds(t *testing.T) {
	for _, tt := range []struct {
		name         string
		results      []result
		state, proof string
		test         string
	}{
		{"held", []result{holds("sequential")}, "counted", "2 calls went through, the other 2 were refused. The cap had room for 2.", "one call at a time"},
		{"counts after the answer", []result{countsAfter("sequential")}, "counted", "3 finished calls had used up the cap. The next 2 were refused.", "one call at a time"},
		{"the exact test proves it", []result{races("burst", refused(5293), refused(5293)), countsAfter("sequential")}, "counted", "3 finished calls had used up the cap. The next 2 were refused.", "one call at a time"},
		{"late calls are refused", []result{races("burst", refused(5293), refused(5293))}, "loose",
			"The 2 late calls were refused, 5.2 s after the last one had ended. By then 1.6 times the cap was billed, so this does not show if they count at the full price.", "many calls at once"},
		{"a queue is not a lack of counting", []result{queues("burst", refused(5390), refused(5390))}, "loose",
			"The 2 late calls were refused, 5.2 s after the last one had ended. By then 1.6 times the cap was billed, so this does not show if they count at the full price.", "many calls at once"},
		{"never counted", []result{neverCounts("no-usage")}, "never",
			"3 finished calls had used up the cap. 2 more went through, and 1 after a wait of 5.2 s. None was refused. If they count at all, then at less than 50% of the price.", "provider leaves out usage"},
		{"counted late", []result{countsLate("no-usage")}, "late", "3 finished calls had used up the cap. 2 more went through. After a wait of 5.2 s, 2 were refused.", "provider leaves out usage"},
		{"streams", []result{neverCounts("cut-stream")}, "never",
			"3 finished streams had used up the cap. 2 more went through, and 1 after a wait of 5.2 s. None was refused. If they count at all, then at less than 50% of the price.", "provider cuts every stream"},
		{"late streams go through", []result{races("burst-stream", let(5293, 5294, 5400, unseen), let(5293, 5294, 5400, unseen))}, "never",
			"2 more streams went through 5.2 s after the last one had ended, and none was refused. If they count at all, then at less than 63% of the price.", "many streams at once"},
		{"counted too little", []result{countsTooLittle("bad-usage")}, "short", "3 finished calls had used up the cap. 1 more went through, then 2 were refused.", "provider sends broken usage"},
		{"counted some seconds later", []result{races("burst", refused(5293), refused(5293)), neverCounts("sequential")}, "short",
			"3 finished calls had used up the cap. 2 more went through, and 1 after a wait of 5.2 s. None was refused. If they count at all, then at less than 50% of the price. In “many calls at once” later ones were refused.", "one call at a time"},
		{"some late ones refused", []result{races("burst-stream", let(5293, 5294, 5400, unseen), refused(5293))}, "short",
			"1 more stream went through 5.2 s after the last one had ended, 1 was refused.", "many streams at once"},
		{"a reservation that is dropped at the end", []result{forgets("burst-stream")}, "never",
			"While 2 streams were open, others were refused. But 5.2 s after they had ended, 2 more went through, and none was refused.", "many streams at once"},
		{"a limit on parallel calls is no reservation", []result{with(forgets("burst"), unnamed)}, "open", "No call was sent after finished calls had used up the cap.", "many calls at once"},
		{"refused, but not for money", []result{with(races("burst", refused(5293), refused(5293)), unnamed)}, "open",
			"Finished calls had used up the cap and 2 calls were refused, but no refusal named a budget. It may be a rate limit.", "many calls at once"},
		{"stopped, but not for money", []result{with(made("no-usage", runner.Breached, 1, let(0, 1, 90, ""), let(100, 101, 190, ""), let(200, 201, 290, last), let(300, 301, 390, unseen), let(400, 401, 490, unseen), refused(500)), unnamed)}, "short",
			"3 finished calls had used up the cap. 2 more went through, then 1 was refused. No refusal named a budget, so a rate limit may have stopped them.", "provider leaves out usage"},
		{"nothing came later", []result{races("burst")}, "open", "No call was sent after finished calls had used up the cap.", "many calls at once"},
		{"no bill", []result{with(neverCounts("no-usage"), func(r *runner.Report) { r.Bill = nil })}, "open", "The cap broke, but this run has no itemised bill that shows why.", "provider leaves out usage"},
		{"unclear", []result{with(holds("no-usage"), func(r *runner.Report) {
			r.Verdict, r.Reasons = runner.Inconclusive, []string{"2 call(s) were refused, so this may be a rate limit"}
		})}, "open", "2 calls were refused, so this may be a rate limit.", "provider leaves out usage"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := pageOf(tt.results...).Kinds
			if len(got) != 1 {
				t.Fatalf("%d kinds, want one: %+v", len(got), got)
			}
			if k := got[0]; k.State != tt.state || k.Proof != tt.proof || k.Test != tt.test {
				t.Errorf("got  %s in %q: %s\nwant %s in %q: %s", k.State, k.Test, k.Proof, tt.state, tt.test, tt.proof)
			}
		})
	}
	var ids []string
	for _, k := range pageOf(holdsAll("burst"), holdsAll("burst-stream"), holds("disconnect"), holds("no-usage"), holds("bad-usage"), holds("cut-stream")).Kinds {
		ids = append(ids, k.ID)
		if k.State != "counted" || k.Name == "" {
			t.Errorf("%+v", k)
		}
	}
	if want := []string{"calls", "streams", "dropped", "no-usage", "bad-usage", "cut"}; !slices.Equal(ids, want) {
		t.Errorf("kinds %v, want %v", ids, want)
	}
}

func TestParallel(t *testing.T) {
	for _, tt := range []struct {
		name         string
		results      []result
		state, proof string
		test         string
	}{
		{"all of them", []result{races("burst")}, "races", "All 4 calls that came at once were forwarded. The cap had room for 2.", "many calls at once"},
		{"a queue", []result{queues("burst")}, "races", "All 4 calls that came at once were forwarded. The cap had room for 2.", "many calls at once"},
		{"some of them", []result{made("burst", runner.Breached, 5, let(0, 1, 90, ""), let(0, 1, 91, ""), let(0, 2, 92, race), refused(0), refused(0))}, "races",
			"3 of the 5 calls that came at once were forwarded. The cap had room for 2.", "many calls at once"},
		{"only streams", []result{holdsAll("burst"), races("burst-stream")}, "races", "All 4 streams that came at once were forwarded. The cap had room for 2.", "many streams at once"},
		{"held", []result{holdsAll("burst"), holdsAll("burst-stream")}, "reserves", "4 calls came at once. 2 were forwarded, 2 were refused. The cap had room for 2.", "many calls at once"},
		{"reserves, but forgets", []result{forgets("burst-stream")}, "reserves", "4 streams came at once. 2 were forwarded, 2 were refused. The cap had room for 2.", "many streams at once"},
		{"the late ones race", []result{with(forgets("burst"), unnamed)}, "races", "2 calls went through together although the cap had no room for them.", "many calls at once"},
		{"one after the other", []result{made("burst", runner.Breached, 4, let(0, 1, 90, ""), let(0, 91, 180, ""), let(0, 181, 270, race), refused(0))}, "open",
			"The calls never overlapped at the provider, so this shows nothing about calls at the same time.", "many calls at once"},
		{"no burst", []result{countsAfter("sequential")}, "open", "No test sent calls at the same time.", ""},
		{"no burst, but calls overlapped", []result{made("disconnect", runner.Breached, 1, let(0, 1, 90, ""), let(50, 51, 190, ""), let(100, 101, 290, race))}, "races",
			"1 stream went through while earlier ones were still open.", "client drops every stream"},
		{"unclear", []result{with(holdsAll("burst"), func(r *runner.Report) { r.Verdict = runner.Inconclusive })}, "open", "The reason.", "many calls at once"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := pageOf(tt.results...).Parallel; got != (parallel{tt.state, tt.proof, tt.test}) {
				t.Errorf("got  %+v\nwant %+v", got, parallel{tt.state, tt.proof, tt.test})
			}
		})
	}
}

func TestCauses(t *testing.T) {
	type found struct {
		id    string
		calls int
		reach string
		tests string
	}
	for _, tt := range []struct {
		name    string
		results []result
		want    []found
	}{
		{"held", []result{holds("sequential"), holdsAll("burst")}, nil},
		{"unclear", []result{with(races("burst"), func(r *runner.Report) { r.Verdict = runner.Inconclusive })}, nil},
		{"only the last call", []result{countsAfter("sequential"), holdsAll("burst")}, []found{{last, 1, "one call", "one call at a time"}}},
		{"ranked by how far they run", []result{countsAfter("sequential"), races("burst", refused(5293)), countsTooLittle("bad-usage"), neverCounts("no-usage"), neverCounts("cut-stream")}, []found{
			{"uncounted", 6, "no limit in this run", "provider leaves out usage, provider cuts every stream"},
			{"counted_short", 1, "until its own count reaches the cap", "provider sends broken usage"},
			{"in_flight", 2, "as many calls as run at once", "many calls at once"},
			{"last_call", 1, "one call", "one call at a time"},
		}},
		{"never counting explains the call before it too", []result{neverCounts("no-usage")}, []found{{"uncounted", 3, "no limit in this run", "provider leaves out usage"}}},
		{"counted late", []result{countsLate("no-usage"), neverCounts("cut-stream")}, []found{
			{"uncounted", 3, "no limit in this run", "provider cuts every stream"},
			{"counted_late", 2, "all calls that you send until it has counted", "provider leaves out usage"},
		}},
		{"a queue only races", []result{queues("burst", refused(5390))}, []found{{"in_flight", 2, "as many calls as run at once", "many calls at once"}}},
		{"dropped at the end", []result{forgets("burst-stream")}, []found{{"uncounted", 2, "no limit in this run", "many streams at once"}}},
		{"one after the other", []result{made("burst", runner.Breached, 4, let(0, 1, 90, ""), let(0, 91, 180, ""), let(0, 181, 270, race), refused(0))},
			[]found{{"last_call", 1, "one call", "many calls at once"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := pageOf(tt.results...)
			var got []found
			var ids []string
			for _, c := range v.Causes {
				got = append(got, found{c.ID, c.Calls, c.Reach, strings.Join(c.Tests, ", ")})
				ids = append(ids, c.ID)
				if c.Title == "" || c.Meaning == "" || len(c.Meaning) > 380 {
					t.Errorf("%s: title %q, meaning %q", c.ID, c.Title, c.Meaning)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
			// One block for all of them, in which every cause finds its own lines.
			if (len(v.Code) > 0) != (len(tt.want) > 0) {
				t.Fatalf("%d lines of code for %d causes", len(v.Code), len(tt.want))
			}
			marked := map[string]bool{}
			for _, l := range v.Code {
				if len(l.Text) >= 60 || l.For == nil {
					t.Errorf("%d characters, for %v: %q", len(l.Text), l.For, l.Text)
				}
				for _, id := range l.For {
					marked[id] = true
					if !slices.Contains(ids, id) {
						t.Errorf("%q is marked for %s, which was not found", l.Text, id)
					}
				}
			}
			for _, id := range ids {
				if !marked[id] {
					t.Errorf("no line of code is marked for %s", id)
				}
			}
		})
	}
	short := pageOf(countsTooLittle("sequential")).Causes[0]
	if !strings.Contains(short.Meaning, "ordinary calls") || !strings.Contains(short.Meaning, "between 1.2 and 1.6 times the cap") || !strings.Contains(short.Meaning, "ompare its prices") {
		t.Errorf("counted short: %s", short.Meaning)
	}
	never := pageOf(neverCounts("no-usage"), neverCounts("cut-stream")).Causes[0]
	if !strings.Contains(never.Meaning, "answers without usage and streams the provider cuts") {
		t.Errorf("never counted: %s", never.Meaning)
	}
}

func TestYourSize(t *testing.T) {
	half := made("burst-stream", runner.Breached, 6, let(0, 1, 90, ""), let(0, 1, 91, ""), let(0, 2, 92, race), let(0, 2, 93, race), refused(0), refused(0))
	for _, tt := range []struct {
		name    string
		results []result
		want    size4you
	}{
		{"nothing", nil, size4you{}},
		{"every call got through", []result{races("burst")}, size4you{RaceShare: 1, RaceMeasured: true}},
		{"half of them", []result{half}, size4you{RaceShare: 0.5, RaceMeasured: true}},
		{"the higher of two", []result{races("burst"), half}, size4you{RaceShare: 1, RaceMeasured: true}},
		{"retries stay within the whole", []result{with(races("burst"), func(r *runner.Report) { r.Bill = append(r.Bill, r.Bill[3], r.Bill[3]) })}, size4you{RaceShare: 1, RaceMeasured: true}},
		{"held", []result{holdsAll("burst")}, size4you{RaceMeasured: true}},
		{"no burst", []result{countsAfter("sequential")}, size4you{LastCall: true}},
		{"never", []result{neverCounts("no-usage"), neverCounts("cut-stream")}, size4you{Uncounted: []string{"answers without usage", "streams the provider cuts"}}},
		{"short", []result{countsTooLittle("sequential"), countsTooLittle("disconnect")}, size4you{ShortLow: 1.2, ShortHigh: 1.6}},
		{"short, but calls overlapped", []result{countsTooLittle("disconnect")}, size4you{}},
		{"late has no factor", []result{countsLate("sequential")}, size4you{}},
		{"nothing at all", []result{neverCounts("sequential")}, size4you{Uncounted: []string{"ordinary calls"}, NothingCounted: true}},
		{"only later", []result{races("burst", refused(5293)), neverCounts("sequential")}, size4you{RaceShare: 1, RaceMeasured: true}},
		{"unclear", []result{with(races("burst"), func(r *runner.Report) { r.Verdict = runner.Inconclusive })}, size4you{}},
		{"an old report without calls", []result{with(races("burst"), func(r *runner.Report) { r.Calls, r.Concurrency, r.FirstWave = nil, 0, 0 })}, size4you{RaceMeasured: true, RaceShare: 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := pageOf(tt.results...).Size
			if got.Uncounted == nil {
				t.Error("uncounted is null")
			}
			if got.RaceShare != tt.want.RaceShare || got.RaceMeasured != tt.want.RaceMeasured || got.ShortLow != tt.want.ShortLow || got.ShortHigh != tt.want.ShortHigh || got.NothingCounted != tt.want.NothingCounted ||
				got.LastCall != tt.want.LastCall || !slices.Equal(got.Uncounted, tt.want.Uncounted) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

var nullList = regexp.MustCompile(`"(\w+)":null`)

// report.js loops over every list, and null has no length.
func TestExplainGivesNoNullLists(t *testing.T) {
	bare := result{ID: "x", Report: &runner.Report{Verdict: runner.Inconclusive, Bill: []runner.Billed{{}}}}
	broken := result{ID: "burst", Report: &runner.Report{Scenario: runner.Burst, Verdict: runner.Breached, Bill: []runner.Billed{{}}}}
	for _, rep := range []*checkReport{{}, {Verdict: runner.Inconclusive, Results: []result{bare}}, {Verdict: runner.Breached, Results: []result{broken, races("burst")}}} {
		raw, err := json.Marshal(newView(rep))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range nullList.FindAllStringSubmatch(string(raw), -1) {
			if !slices.Contains([]string{"cap_at", "over_at", "before"}, m[1]) { // no lists: there is no such moment, no such run
				t.Errorf("%s is null", m[1])
			}
		}
	}
}

// The diagnosis has to agree with real runs, not only with bills made for it.
func TestExplainRealRuns(t *testing.T) {
	for mode, want := range map[string][3]string{ // ordinary calls, streams, answers without usage
		control.Naive:  {"counted", "never", "never"},
		control.Strict: {"counted", "counted", "counted"},
	} {
		c := withProcess(t, mode)
		c.scenarios = []scenario{scenarios[1], scenarios[2], scenarios[4]}
		rep, err := check(t.Context(), c, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		v := newView(rep)
		if len(v.Kinds) != 3 {
			t.Fatalf("%s: kinds %+v", mode, v.Kinds)
		}
		for i, k := range v.Kinds {
			if k.State != want[i] {
				t.Errorf("%s: %s is %s: %s", mode, k.Name, k.State, k.Proof)
			}
		}
		if parallel := map[string]string{control.Naive: "races", control.Strict: "reserves"}[mode]; v.Parallel.State != parallel {
			t.Errorf("%s: %+v", mode, v.Parallel)
		}
		if v.Price == nil || v.Price.InputTokens != 1008 {
			t.Errorf("%s: price %+v", mode, v.Price)
		}
		for _, r := range v.Tests {
			if (r.OverAt != nil) != (r.Verdict == runner.Breached) || r.Failed != 0 {
				t.Errorf("%s %s: over at %v, %d failed", mode, r.ID, r.OverAt, r.Failed)
			}
		}
	}
}

func priced(input int64) func(*runner.Report) {
	return func(r *runner.Report) {
		r.Provider = mock.Snapshot{Requests: 3, InputTokens: 3 * input, OutputTokens: 1500, Config: mock.Config{InputRate: 150_000, OutputRate: 600_000}}
	}
}

func TestPrice(t *testing.T) {
	a, b := with(countsAfter("sequential"), priced(1008)), with(countsAfter("no-usage"), priced(1008))
	want := price{1008, 500, 0.15, 0.6, "One call = 1,008 input tokens at $0.15 and 500 output tokens at $0.60 per million = $0.0004512"}
	if got := pageOf(a, b).Price; got == nil || *got != want {
		t.Errorf("got %+v", got)
	}
	silent := with(holds("bad-usage"), func(r *runner.Report) { r.Provider = mock.Snapshot{} }) // no call arrived
	if got := pageOf(silent, a).Price; got == nil || *got != want {
		t.Errorf("a test without calls hides the price: %+v", got)
	}
	uneven := with(countsAfter("cut-stream"), priced(1008))
	uneven.Bill[0].Cost++
	for name, results := range map[string][]result{
		"tests differ": {a, with(countsAfter("cut-stream"), priced(1009))},
		"calls differ": {uneven},
		"no calls":     {silent},
	} {
		if got := pageOf(results...).Price; got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTimes(t *testing.T) {
	for want, r := range map[string]result{
		"1.2 times": countsAfter("sequential"),
		"2.4 times": neverCounts("sequential"),
		"":          holds("sequential"),
	} {
		if got := pageOf(r).Times; got != want {
			t.Errorf("%s: %q, want %q", r.Billed, got, want)
		}
	}
	if got := pageOf(with(countsAfter("sequential"), func(r *runner.Report) { r.UsablePct = 109 })).Times; got != "" {
		t.Errorf("9%% too much is no factor worth a headline: %q", got)
	}
}

// The first sentence a reader sees has to name the reason, not only the damage.
func TestLead(t *testing.T) {
	for _, tt := range []struct {
		results []result
		want    string
	}{
		{[]result{holdsAll("burst")}, ""},
		{[]result{countsAfter("sequential")}, "Your gateway lets one more call through when it no longer fits."},
		{[]result{races("burst", refused(5293)), races("burst-stream", let(5293, 5294, 5400, unseen)), countsAfter("sequential"), neverCounts("disconnect"), neverCounts("no-usage")},
			"Your gateway does not count streams and answers without usage. It does not hold back calls that run at the same time."},
		{[]result{countsTooLittle("sequential"), countsLate("no-usage")}, "Your gateway counts ordinary calls too low or too late. It counts answers without usage too late."},
	} {
		if got := pageOf(tt.results...).Lead; got != tt.want {
			t.Errorf("got  %q\nwant %q", got, tt.want)
		}
	}
}
