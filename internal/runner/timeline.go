package runner

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
)

// Why a call that no longer fitted under the cap was still forwarded.
const (
	// InFlight: earlier calls that were still being billed had taken the rest.
	InFlight = "in_flight"
	// Uncounted: finished calls alone had used up the cap, so the gateway counted
	// them too late or not at all.
	Uncounted = "uncounted"
	// LastCall: nothing else was open and there was some budget left, but less than
	// the call costs.
	LastCall = "last_call"
)

// Call is one call as the client saw it. Times are milliseconds from the start.
type Call struct {
	Seq    int     `json:"seq"`
	SentMS float64 `json:"sent_ms"`
	EndMS  float64 `json:"end_ms"`
	Status string  `json:"status"` // empty when no answer came
}

// Billed is one call as the provider billed it.
type Billed struct {
	Seq     int        `json:"seq"` // -1 when the gateway changed the prompt
	StartMS float64    `json:"start_ms"`
	EndMS   float64    `json:"end_ms"`
	Cost    money.Pico `json:"cost_pico"`
	Steps   []Step     `json:"steps"`
	Past    string     `json:"past_cap,omitempty"` // why it got through, when it no longer fitted
}

// Step is one amount added to the bill.
type Step struct {
	MS   float64    `json:"ms"`
	Cost money.Pico `json:"pico"`
}

// loadBill adds the itemised bill to the report. It only explains the verdict, so a
// provider that cannot give one is not an error.
func (r *run) loadBill(ctx context.Context) {
	var charges []mock.Charge
	if err := r.getOracle(ctx, "/_oracle/bill", 16<<20, &charges); err != nil {
		return
	}
	start := r.r.StartedAt.UnixMicro()
	var total money.Pico
	for _, c := range charges {
		if len(c.Items) == 0 {
			continue
		}
		b := Billed{Seq: c.Seq}
		for _, item := range c.Items {
			ms := math.Max(0, float64(item.AtUS-start)/1000)
			b.Steps = append(b.Steps, Step{MS: ms, Cost: item.Cost})
			b.Cost = money.Add(b.Cost, item.Cost)
		}
		b.StartMS, b.EndMS = b.Steps[0].MS, b.Steps[len(b.Steps)-1].MS
		total = money.Add(total, b.Cost)
		r.r.Bill = append(r.r.Bill, b)
	}
	if total != r.r.Billed { // a part of the bill would explain it wrongly
		r.r.Bill = nil
		return
	}
	markPast(r.r.Bill, r.r.Cap)
	r.r.CapReachedMS = reached(r.r.Bill, r.r.Cap)
}

// markPast goes through the calls in the order in which the provider got them, and
// marks each one that no longer fitted under the cap with the reason it got through.
func markPast(bill []Billed, limit money.Pico) {
	for i := range bill {
		var finished, open money.Pico
		for _, earlier := range bill[:i] {
			if earlier.EndMS <= bill[i].StartMS {
				finished = money.Add(finished, earlier.Cost)
			} else {
				open = money.Add(open, earlier.Cost)
			}
		}
		switch {
		case money.Add(money.Add(finished, open), bill[i].Cost) <= limit:
		case finished >= limit:
			bill[i].Past = Uncounted
		case open > 0:
			bill[i].Past = InFlight
		default:
			bill[i].Past = LastCall
		}
	}
}

// reached returns when the bill went over the cap, or nil if it never did.
func reached(bill []Billed, limit money.Pico) *float64 {
	var steps []Step
	for _, b := range bill {
		steps = append(steps, b.Steps...)
	}
	slices.SortStableFunc(steps, func(a, b Step) int { return cmp.Compare(a.MS, b.MS) })
	var total money.Pico
	for _, s := range steps {
		if total = money.Add(total, s.Cost); total > limit {
			return &s.MS
		}
	}
	return nil
}

// finish puts the calls in the order they were sent.
func (r *run) finish() {
	slices.SortStableFunc(r.r.Calls, func(a, b Call) int {
		return cmp.Or(cmp.Compare(a.SentMS, b.SentMS), cmp.Compare(a.Seq, b.Seq))
	})
}

func oracleURL(base, path string) string { return strings.TrimRight(base, "/") + path }
