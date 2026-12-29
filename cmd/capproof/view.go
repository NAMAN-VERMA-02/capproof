package main

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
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
	BeforeNote string `json:"before_note,omitempty"`
	Tests      []test `json:"tests"`
}

// test is one scenario.
type test struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Verdict    string   `json:"verdict"`
	Story      string   `json:"story"` // what happened, in one or two sentences
	Billed     float64  `json:"billed"`
	BilledText string   `json:"billed_text"`
	Pct        float64  `json:"pct"` // of the cap
	Fits       int64    `json:"fits"`
	Reached    int64    `json:"reached"` // calls that reached the provider
	Past       int      `json:"past"`    // calls that no longer fitted
	Sent       int      `json:"sent"`
	Refused    int      `json:"refused"`
	CallCost   float64  `json:"call_cost"`
	CapAt      *float64 `json:"cap_at"` // when the bill went over the cap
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
	Verdict string  `json:"verdict"`
	Billed  float64 `json:"billed"`
	Pct     float64 `json:"pct"`
}

// cause is one weakness of the gateway, found in one or more scenarios.
type cause struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Meaning string   `json:"meaning"`
	Fix     string   `json:"fix"`
	Code    string   `json:"code"`
	Calls   int      `json:"calls"` // calls that got through because of it
	Cost    float64  `json:"cost"`  // and what they were billed
	Share   float64  `json:"share"` // of all causes together, 0 to 100
	Tests   []string `json:"tests"`
}

// size4you feeds the estimate for the reader's own budget.
type size4you struct {
	// RaceShare is how many of the calls that should have been stopped in a burst got
	// through, from 0 to 1.
	RaceShare float64 `json:"race_share"`
	// Uncounted names the scenarios in which finished calls were not counted.
	Uncounted []string `json:"uncounted"`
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
			Fits: r.CallsCapAllows, Reached: r.Provider.Requests, Sent: r.Sent, Refused: r.Sent - r.Admitted, CallCost: usd(r.CallCost),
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
	v.Causes = causes(rep.Results)
	var past float64
	for _, c := range v.Causes {
		past += c.Cost
	}
	for i := range v.Causes {
		v.Causes[i].Share = v.Causes[i].Cost / past * 100
	}
	v.Size = yourSize(rep.Results)
	return v
}

// Percent prints a share of the cap for the page.
func (t test) Percent() string { return strconv.FormatFloat(t.Pct, 'f', 1, 64) + "%" }

// Over is how far the bill went past the cap, in dollars, or zero.
func (v view) Over() string { return dollars(max(0, v.Worst.Billed-v.Cap)) }

// Left is how much of the cap the highest bill did not use, or zero.
func (v view) Left() string { return dollars(max(0, v.Cap-v.Worst.Billed)) }

// dollars prints an amount the way the rest of capproof does.
func dollars(amount float64) string { return money.Pico(math.Round(amount * 1e12)).String() }
