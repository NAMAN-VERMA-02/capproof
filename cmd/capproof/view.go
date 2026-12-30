package main

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// view is what the report page shows. The template prints it and report.js draws it
// from the same values as JSON. Amounts are dollars and times are milliseconds.
type view struct {
	Verdict   string    `json:"verdict"`
	Headline  string    `json:"headline"`
	Target    string    `json:"target"`
	Model     string    `json:"model"`
	Format    string    `json:"format"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	Cap       float64   `json:"cap"`
	CapText   string    `json:"cap_text"`
	Worst     *test     `json:"-"` // the highest bill
	Broken    int       `json:"broken"`
	Unclear   int       `json:"unclear"`
	Causes    []cause   `json:"causes"`
	Size      size4you  `json:"size"`
	Before    string    `json:"before,omitempty"` // date of the run it is compared with
	// BeforeNote says why the percentages of the two runs are not like for like, if so.
	BeforeNote string     `json:"before_note,omitempty"`
	Kinds      []kind     `json:"kinds"`
	Parallel   parallel   `json:"parallel"`
	Code       []codeLine `json:"code"`            // the one change that removes all causes; empty without causes
	Price      *price     `json:"price,omitempty"` // nil when the calls were not all of one size
	Times      string     `json:"times"`           // the highest bill, as "3.5 times" the cap; empty when it is near or below
	File       string     `json:"file"`            // name of the page, for the next command
	Lead       string     `json:"lead"`            // why the cap broke, in short sentences
	Next       string     `json:"next"`
	Command    string     `json:"command"`
	Tests      []test     `json:"tests"`
}

// kind is one kind of call, and whether the gateway counts it once it has finished.
type kind struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // counted, loose, late, short, never or open
	Proof string `json:"proof"`
	Test  string `json:"test"` // the name of the test that shows it
}

// parallel says what happens to calls that arrive while others still run.
type parallel struct {
	State string `json:"state"` // reserves, races or open
	Proof string `json:"proof"`
	Test  string `json:"test"`
}

// codeLine is one line of the fix. For names the causes that were found and need it.
type codeLine struct {
	Text string   `json:"text"`
	Note string   `json:"note"`
	For  []string `json:"for"`
}

// price is what one call costs at the provider.
type price struct {
	InputTokens   int64   `json:"input_tokens"`
	OutputTokens  int64   `json:"output_tokens"`
	InputPerMTok  float64 `json:"input_per_mtok"`
	OutputPerMTok float64 `json:"output_per_mtok"`
	Text          string  `json:"text"`
}

// test is one scenario.
type test struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	About      string   `json:"about"` // what the test does
	Verdict    string   `json:"verdict"`
	Story      string   `json:"story"` // what happened, in one or two sentences
	Billed     float64  `json:"billed"`
	BilledText string   `json:"billed_text"`
	Pct        float64  `json:"pct"` // of the cap
	Fits       int64    `json:"fits"`
	Reached    int64    `json:"reached"` // calls that reached the provider
	Past       int      `json:"past"`    // calls that no longer fitted
	Sent       int      `json:"sent"`
	Wave       int      `json:"wave"`    // calls sent before the wait
	Refused    int      `json:"refused"` // turned away in a way that may be about the budget
	Failed     int      `json:"failed"`  // any other call without a good answer
	CallCost   float64  `json:"call_cost"`
	OverAt     *float64 `json:"over_at"` // when the provider got the first call past the cap
	CapAt      *float64 `json:"cap_at"`  // when the billed amount crossed the cap
	Calls      []sent   `json:"calls"`
	Bill       []billed `json:"bill"`
	Reasons    []string `json:"reasons"`
	Warnings   []string `json:"warnings"`
	Answers    []answer `json:"answers"`
	Before     *before  `json:"before"`
}

// sent is one call as the client saw it. Status is empty when no answer came.
type sent struct {
	Seq    int     `json:"seq"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Status string  `json:"status"`
}

// billed is one call as the provider billed it, in the order of arrival. Past says why
// it got through when it no longer fitted: in_flight, uncounted or last_call.
type billed struct {
	Seq   int          `json:"seq"`
	Start float64      `json:"start"`
	End   float64      `json:"end"`
	Cost  float64      `json:"cost"`
	Steps [][2]float64 `json:"steps"` // time and amount
	Past  string       `json:"past"`
}

type answer struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
	Sample string `json:"sample"`
}

// before is the same scenario in an earlier run.
type before struct {
	Verdict    string  `json:"verdict"`
	Billed     float64 `json:"billed"`
	BilledText string  `json:"billed_text"`
	Pct        float64 `json:"pct"`
}

// cause is one weakness of the gateway, found in one or more scenarios.
type cause struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Meaning string   `json:"meaning"`
	Reach   string   `json:"reach"` // how far past the cap it can go
	Calls   int      `json:"calls"` // calls that got through because of it
	Tests   []string `json:"tests"`
}

// size4you feeds the estimate for the reader's own budget.
type size4you struct {
	// RaceShare is how many of the calls that should have been stopped in a burst got
	// through, from 0 to 1.
	RaceShare    float64 `json:"race_share"`
	RaceMeasured bool    `json:"race_measured"`
	// Uncounted names the kinds of calls that are never counted.
	Uncounted []string `json:"uncounted"`
	// NothingCounted is set when not even ordinary calls are counted.
	NothingCounted bool `json:"nothing_counted"`
	// A gateway that counts too low began to refuse when the bill stood between these two
	// multiples of the cap. Both are 0 when that was not measured.
	ShortLow  float64 `json:"short_low"`
	ShortHigh float64 `json:"short_high"`
	LastCall  bool    `json:"last_call"` // one call more than fits gets through
}

func usd(p money.Pico) float64 { return p.USD() }

func newView(rep *checkReport) *view {
	v := &view{
		Verdict: rep.Verdict, Headline: rep.Headline(), Target: rep.Target, Model: rep.Model, Format: rep.Format,
		Version: rep.Version, StartedAt: rep.StartedAt, CapText: "$" + rep.Cap,
		Broken: rep.count(runner.Breached), Unclear: rep.count(runner.Inconclusive),
		Tests: []test{},
	}
	if rep.old != nil {
		v.Before, v.BeforeNote = rep.oldDate(), rep.unlike()
	}
	for _, r := range rep.Results {
		v.Cap = usd(r.Cap)
		t := test{
			ID: r.ID, Name: r.Name, Verdict: r.Verdict, Story: story(r), Billed: usd(r.Billed), BilledText: r.Billed.String(), Pct: r.UsablePct,
			Fits: r.CallsCapAllows, Reached: r.Provider.Requests, Sent: r.Sent, Wave: splitCalls(r).wave, Refused: r.Refused, Failed: r.Sent - r.Admitted - r.Refused, About: about(r), CallCost: usd(r.CallCost),
			CapAt: r.CapReachedMS, Before: rep.earlier(r.ID),
			// Lists start empty and not nil: report.js loops over them, and null has no length.
			Calls: []sent{}, Bill: []billed{}, Answers: []answer{},
			Reasons: append([]string{}, r.Reasons...), Warnings: append([]string{}, r.Warnings...),
		}
		for _, c := range r.Calls {
			t.Calls = append(t.Calls, sent{c.Seq, c.SentMS, c.EndMS, c.Status})
		}
		for _, b := range r.Bill {
			one := billed{Seq: b.Seq, Start: b.StartMS, End: b.EndMS, Cost: usd(b.Cost), Steps: [][2]float64{}, Past: b.Past}
			for _, s := range b.Steps {
				one.Steps = append(one.Steps, [2]float64{s.MS, usd(s.Cost)})
			}
			if b.Past != "" {
				if t.Past == 0 {
					t.OverAt = &one.Start
				}
				t.Past++
			}
			t.Bill = append(t.Bill, one)
		}
		for _, status := range slices.Sorted(maps.Keys(r.Statuses)) {
			t.Answers = append(t.Answers, answer{status, r.Statuses[status], r.Samples[status]})
		}
		if r.TransportErrors > 0 {
			t.Answers = append(t.Answers, answer{"no answer", r.TransportErrors, r.Samples["transport"]})
		}
		v.Tests = append(v.Tests, t)
	}
	if len(v.Tests) > 0 {
		worst := slices.MaxFunc(v.Tests, func(a, b test) int { return cmp.Compare(a.Billed, b.Billed) })
		v.Worst = &worst
	}
	if v.Worst != nil && v.Verdict == runner.Breached && v.Worst.Pct >= 110 { // less is no factor worth a headline
		v.Times = times(v.Worst.Pct)
	}
	v.Kinds, v.Parallel, v.Causes = kinds(rep.Results), together(rep.Results), causes(rep.Results)
	v.Code, v.Price, v.Size = codeFor(v.Causes), priceOf(rep.Results), yourSize(rep.Results)
	v.Lead = lead(rep.Results)
	v.next(cmp.Or(rep.file, "capproof-report.html"))
	return v
}

// next says how to go on. It never shows the real command, which can contain keys.
func (v *view) next(file string) {
	v.File = file
	if strings.ContainsAny(file, " '&()") {
		file = `"` + file + `"`
	}
	v.Command = "capproof check -compare " + file + " ..."
	switch v.Verdict {
	case runner.Breached:
		v.Next = "Then run your command again with this page to compare with. The new page shows what your change did."
	case runner.Held:
		v.Next = "After the next change to your gateway, run your command again with this page to compare with. The new page shows if anything got worse."
	default:
		v.Next, v.Command = "Then run your command again.", ""
	}
}

// Percent prints a share of the cap for the page.
func (t test) Percent() string { return strconv.FormatFloat(t.Pct, 'f', 1, 64) + "%" }

// Left is how much of the cap the highest bill did not use, or zero.
func (v view) Left() string { return dollars(max(0, v.Cap-v.Worst.Billed)) }

// dollars prints an amount the way the rest of capproof does.
func dollars(amount float64) string { return pico(amount).String() }

func pico(amount float64) money.Pico { return money.Pico(math.Round(amount * 1e12)) }
