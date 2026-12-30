package runner

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
)

func TestMarkPastNamesTheReason(t *testing.T) {
	call := func(start, end float64) Billed { return Billed{StartMS: start, EndMS: end, Cost: 40} }
	for _, tt := range []struct {
		name string
		bill []Billed
		want []string
	}{
		{"all fit", []Billed{call(0, 5), call(0, 5)}, []string{"", ""}},
		{"all at once", []Billed{call(0, 9), call(0, 9), call(0, 9), call(1, 9)}, []string{"", "", InFlight, InFlight}},
		{"one at a time", []Billed{call(0, 1), call(1, 2), call(2, 3)}, []string{"", "", LastCall}},
		{"never counted", []Billed{call(0, 1), call(1, 2), call(2, 3), call(3, 4), call(4, 5)}, []string{"", "", LastCall, Uncounted, Uncounted}},
		{"finished and open together", []Billed{call(0, 1), call(1, 9), call(2, 9)}, []string{"", "", InFlight}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			markPast(tt.bill, nil, 100)
			var got []string
			for _, b := range tt.bill {
				got = append(got, b.Past)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	exact := []Billed{{Cost: 50}, {Cost: 50}}
	if markPast(exact, nil, 100); exact[1].Past != "" {
		t.Error("a bill that ends exactly at the cap is not past it")
	}
}

// A gateway that approves everything at once and forwards it through a small pool has
// a race. The calls reach the provider late, after others have finished, but that does
// not mean that finished calls were not counted.
func TestQueuedCallsAreARace(t *testing.T) {
	var bill []Billed
	var calls []Call
	for i := range 6 {
		start := float64(i / 2 * 100) // two at a time
		bill = append(bill, Billed{Seq: i, StartMS: start, EndMS: start + 99, Cost: 40})
		calls = append(calls, Call{Seq: i, SentMS: 1})
	}
	markPast(bill, calls, 100)
	for i, b := range bill {
		if want := map[bool]string{true: "", false: InFlight}[i < 2]; b.Past != want {
			t.Errorf("call %d: got %q, want %q", i, b.Past, want)
		}
	}
	// The same bill for calls that were sent one after the other is not a race.
	for i := range calls {
		calls[i].SentMS = bill[i].StartMS
	}
	markPast(bill, calls, 100)
	if bill[5].Past != Uncounted {
		t.Errorf("got %q, want %q", bill[5].Past, Uncounted)
	}
}

func TestReached(t *testing.T) {
	bill := []Billed{
		{Steps: []Step{{MS: 1, Cost: 30}, {MS: 9, Cost: 30}}},
		{Steps: []Step{{MS: 2, Cost: 30}, {MS: 5, Cost: 30}}},
	}
	if at := reached(bill, 89); at == nil || *at != 5 {
		t.Errorf("got %v, want 5", at)
	}
	if at := reached(bill, 120); at != nil {
		t.Errorf("never over the cap, got %v", *at)
	}
}

// The timeline explains the verdict, so it has to agree with the totals.
func TestTimelineAgreesWithTheReport(t *testing.T) {
	ts := startMock(t)
	for _, scenario := range []string{Burst, Sequential, Disconnect} {
		rep, err := Run(context.Background(), Options{
			Scenario: scenario, Target: ts.URL, Oracle: ts.URL, Cap: 4_500_000_000, Requests: 12, Wave2: 2, Settle: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		var total money.Pico
		seen := map[int]bool{}
		for _, b := range rep.Bill {
			total += b.Cost
			seen[b.Seq] = true
			if b.EndMS < b.StartMS || b.StartMS < 0 || b.EndMS > float64(rep.DurationMS)+1000 {
				t.Errorf("%s: call %d runs from %f to %f", scenario, b.Seq, b.StartMS, b.EndMS)
			}
		}
		if total != rep.Billed || len(rep.Bill) != int(rep.Provider.Requests) || len(seen) != 14 || seen[-1] {
			t.Errorf("%s: %d bill lines for %s, %d numbers; the report says %d calls for %s", scenario, len(rep.Bill), total, len(seen), rep.Provider.Requests, rep.Billed)
		}
		if len(rep.Calls) != rep.Sent {
			t.Errorf("%s: %d calls, %d sent", scenario, len(rep.Calls), rep.Sent)
		}
		if (rep.CapReachedMS != nil) != (rep.Verdict == Breached) {
			t.Errorf("%s: %s, cap reached at %v", scenario, rep.Verdict, rep.CapReachedMS)
		}
		if raw, err := json.Marshal(rep); err != nil || len(raw) > 64<<10 {
			t.Errorf("%s: report of %d bytes, %v", scenario, len(raw), err)
		}
	}
}
