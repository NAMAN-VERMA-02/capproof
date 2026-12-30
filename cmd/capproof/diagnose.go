package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// This file works out what the gateway counts. Every state comes from what it let
// through and what it refused after the cap was used up, and never from a guess.

// States of a kind of call.
const (
	counted = "counted" // refused once finished calls had used up the cap
	never   = "never"   // more went through, and none was refused
	short   = "short"   // more went through, and later ones were refused
	open    = "open"    // this run does not show it
)

// kindsOfCalls says which tests show whether a kind is counted, the most exact one first.
var kindsOfCalls = []struct {
	id, name string
	tests    []string
}{
	{"calls", "ordinary calls", []string{"sequential", "burst"}},
	{"streams", "streams", []string{"burst-stream"}},
	{"dropped", "streams the client leaves", []string{"disconnect"}},
	{"no-usage", "answers without usage", []string{"no-usage"}},
	{"bad-usage", "answers with broken usage", []string{"bad-usage"}},
	{"cut", "streams the provider cuts", []string{"cut-stream"}},
}

// evidence is what one test shows about counting.
type evidence struct {
	state, proof string
	past         int // calls that went through although finished ones had used up the cap
}

func byID(results []result, id string) *result {
	for i := range results {
		if results[i].ID == id {
			return &results[i]
		}
	}
	return nil
}

func kinds(results []result) []kind {
	out := []kind{}
	for _, k := range kindsOfCalls {
		var got *kind
		for _, id := range k.tests {
			r := byID(results, id)
			if r == nil {
				continue
			}
			e := evidenceOf(*r)
			this := &kind{ID: k.id, Name: k.name, State: e.state, Proof: e.proof, Test: r.Name}
			switch {
			case got == nil, got.State == open && e.state != open, got.State == counted && (e.state == never || e.state == short):
				got = this
			case got.State == never && e.state == counted:
				got.State = short
				got.Proof += fmt.Sprintf(" In “%s” later ones were refused.", r.Name)
			}
		}
		if got != nil {
			out = append(out, *got)
		}
	}
	return out
}

// split sorts the calls of a test: which of them the provider got, and which belong to
// the second part of a burst, that is sent after a wait.
type split struct {
	billed           map[int]bool
	wave             int // calls that were sent at once, in a burst
	late, lateBilled int
	gap              float64 // from the end of the last earlier call to the first late one
}

func splitCalls(r result) split {
	s := split{billed: map[int]bool{}, wave: r.Concurrency}
	if s.wave == 0 { // a report of an older version
		s.wave = r.Sent
	}
	var end float64
	for _, b := range r.Bill {
		if b.Seq < s.wave {
			end = max(end, b.EndMS)
		}
		s.billed[b.Seq] = true
	}
	first := math.Inf(1)
	for _, c := range r.Calls {
		if c.Seq >= s.wave {
			s.late++
			first = min(first, c.SentMS)
			if s.billed[c.Seq] {
				s.lateBilled++
			}
		}
	}
	if s.late > 0 {
		s.gap = max(0, first-end)
	}
	return s
}

func evidenceOf(r result) evidence {
	word := noun(r)
	switch {
	case r.Verdict == runner.Inconclusive:
		return evidence{state: open, proof: sentence(strings.Join(r.Reasons, ". "))}
	case r.Verdict == runner.Held:
		return evidence{state: counted, proof: fmt.Sprintf("%s went through, the other %d were refused. The cap had room for %d.", count(int(r.Provider.Requests), word), r.Refused, room(r))}
	case len(r.Bill) == 0:
		return evidence{state: open, proof: "The cap broke, but this run has no itemised bill that shows why."}
	}
	past := 0
	for _, b := range r.Bill {
		if b.Past == runner.Uncounted {
			past++
		}
	}
	finished, at := usedUp(r)
	turned, firstRefused, lastPast := 0, math.Inf(1), 0.0
	s := splitCalls(r)
	for _, c := range r.Calls {
		switch {
		case s.billed[c.Seq]:
			if c.SentMS+runner.ClockSlack >= at {
				lastPast = max(lastPast, c.SentMS)
			}
		case runner.IsRefusal(c.Status) && c.SentMS+runner.ClockSlack >= at:
			turned++
			firstRefused = min(firstRefused, c.SentMS)
		}
	}
	burst, named := r.Scenario == runner.Burst, r.BudgetRefusals > 0
	wait := after(s.gap) + " after the last one had ended"

	switch {
	case past > 0 && burst && turned > 0:
		return evidence{short, fmt.Sprintf("%d more %s went through %s, %s refused.", past, plural(past, word), wait, was(turned)), past}
	case past > 0 && burst:
		return evidence{never, fmt.Sprintf("%d more %s went through %s, and none was refused.", past, plural(past, word), wait), past}
	case past > 0:
		text := fmt.Sprintf("%d finished %s had used up the cap. %d more went through", finished, plural(finished, word), past)
		if turned == 0 {
			return evidence{never, text + ", and none was refused.", past}
		}
		then := " and "
		if firstRefused > lastPast {
			then = ", then "
		}
		text += then + was(turned) + " refused."
		if !named {
			text += " No refusal named a budget, so a rate limit may have stopped them."
		}
		return evidence{short, text, past}
	case turned > 0 && !named:
		return evidence{state: open, proof: fmt.Sprintf("Finished %ss had used up the cap and %s refused, but no refusal named a budget. It may be a rate limit.", word, count(turned, word)+" "+verb(turned))}
	case turned > 0 && burst:
		return evidence{state: counted, proof: fmt.Sprintf("The %s refused, %s. By then %s the cap was billed, so this does not show if they count at the full price.",
			lateOnes(turned, word)+" "+verb(turned), wait, times(r.UsablePct))}
	case turned > 0:
		return evidence{state: counted, proof: fmt.Sprintf("%d finished %s had used up the cap. %s refused.", finished, plural(finished, word), theNext(turned))}
	}
	// It refused calls while others were open, so it reserves. If late calls then go past
	// the cap, the reservation was dropped at the end and nothing took its place.
	forgotten := 0
	for _, b := range r.Bill {
		if burst && b.Past != "" && b.Seq >= s.wave {
			forgotten++
		}
	}
	if held := len(r.Bill) - s.lateBilled; forgotten > 0 && named && s.lateBilled == s.late && held < s.wave {
		return evidence{never, fmt.Sprintf("While %s were open, others were refused. But %s after they had ended, %d more went through, and none was refused.",
			count(held, word), after(s.gap), s.lateBilled), s.lateBilled}
	}
	return evidence{state: open, proof: fmt.Sprintf("No %s was sent after finished %ss had used up the cap.", word, word)}
}

// usedUp says how many finished calls had used up the cap, and when.
func usedUp(r result) (finished int, at float64) {
	byEnd := slices.SortedStableFunc(slices.Values(r.Bill), func(a, b runner.Billed) int { return cmp.Compare(a.EndMS, b.EndMS) })
	var spent money.Pico
	for i, b := range byEnd {
		if spent = money.Add(spent, b.Cost); spent >= r.Cap {
			return i + 1, b.EndMS
		}
	}
	return len(byEnd), math.Inf(1)
}

// together says what happens to calls that arrive while others still run.
func together(results []result) parallel {
	best := parallel{State: open, Proof: "No test sent calls at the same time."}
	rank := map[string]int{open: 0, "reserves": 1, "races": 2}
	for _, r := range results {
		if r.Scenario != runner.Burst {
			continue
		}
		if this := parallelOf(r); best.Test == "" || rank[this.State] > rank[best.State] {
			best = this
		}
	}
	return best
}

func parallelOf(r result) parallel {
	word, s := noun(r), splitCalls(r)
	got := 0
	for seq := range s.billed {
		if seq < s.wave {
			got++
		}
	}
	raced, racedLate := 0, 0
	for _, b := range r.Bill {
		if b.Past == runner.InFlight {
			raced++
			if b.Seq >= s.wave {
				racedLate++
			}
		}
	}
	had := fmt.Sprintf("The cap had room for %d.", room(r))
	switch {
	case r.Verdict == runner.Inconclusive:
		return parallel{open, sentence(strings.Join(r.Reasons, ". ")), r.Name}
	case r.Verdict == runner.Breached && len(r.Bill) == 0:
		return parallel{open, "The cap broke, but this run has no itemised bill that shows why.", r.Name}
	case r.Provider.MaxInFlight < 2:
		return parallel{open, fmt.Sprintf("The %ss never overlapped at the provider, so this shows nothing about %ss at the same time.", word, word), r.Name}
	case raced > racedLate && got == s.wave:
		return parallel{"races", fmt.Sprintf("All %s that came at once were forwarded. %s", count(got, word), had), r.Name}
	case raced > racedLate:
		return parallel{"races", fmt.Sprintf("%d of the %s that came at once were forwarded. %s", got, count(s.wave, word), had), r.Name}
	case r.Verdict == runner.Held || r.BudgetRefusals > 0 && got < s.wave:
		return parallel{"reserves", fmt.Sprintf("%s came at once. %d were forwarded, %d were refused. %s", count(s.wave, word), got, s.wave-got, had), r.Name}
	case racedLate > 0:
		both := s.lateBilled
		return parallel{"races", fmt.Sprintf("%s went through together although the cap had no room for them.", count(both, word)), r.Name}
	}
	return parallel{open, "This run does not show it.", r.Name}
}

// weaknesses lists every way past the cap, the one that can run furthest first.
var weaknesses = []cause{
	{
		ID: "uncounted", Title: "Some calls are never counted", Reach: "no limit",
		Meaning: "When these had used up the cap, more of them went through and none was refused. As long as they come, no budget stops them: %s.",
	},
	{
		ID: "counted_short", Title: "Some calls count too little or too late", Reach: "until its own count reaches the cap",
		Meaning: "Finished calls had used up the cap, but the gateway only noticed later. Compare the prices it uses with the ones below, and check when it writes a call down: %s.",
	},
	{
		ID: runner.InFlight, Title: "Calls at the same time do not see each other", Reach: "as many calls as run at once",
		Meaning: "Each call was let through while others were still open. Together they cost more than the cap had left, but none of them had been billed yet.",
	},
	{
		ID: runner.LastCall, Title: "The last call may cost more than what is left", Reach: "one call",
		Meaning: "Some budget was left, but less than the next call cost. It was forwarded anyway.",
	},
}

// causes finds the weaknesses that the bills show. An inconclusive test is left out,
// since its bill may not belong to this run.
func causes(results []result) []cause {
	found := map[string]*cause{}
	add := func(id string, r result, calls int) {
		if calls == 0 {
			return
		}
		if found[id] == nil {
			found[id] = &cause{ID: id}
		}
		found[id].Calls += calls
		found[id].Tests = append(found[id].Tests, r.Name)
	}
	states := kinds(results)
	var names = map[string][]string{}
	for _, k := range states {
		names[k.State] = append(names[k.State], k.Name)
	}
	for _, r := range results {
		if r.Verdict == runner.Inconclusive {
			continue
		}
		e, n := evidenceOf(r), map[string]int{}
		s := splitCalls(r)
		for _, b := range r.Bill {
			past := b.Past
			switch {
			case past == "" || past == runner.Uncounted:
				continue
			case e.past > 0 && (past == runner.LastCall || r.Scenario == runner.Burst && b.Seq >= s.wave):
				continue // the call before them, or a part of them
			case past == runner.InFlight && r.Provider.MaxInFlight < 2:
				past = runner.LastCall // nothing else was open at the provider
			}
			n[past]++
		}
		uncounted := "uncounted"
		if e.state == short || slices.ContainsFunc(states, func(k kind) bool { return k.State == short && k.Test == r.Name }) {
			uncounted = "counted_short"
		}
		add(uncounted, r, e.past)
		add(runner.InFlight, r, n[runner.InFlight])
		add(runner.LastCall, r, n[runner.LastCall])
	}
	out := []cause{}
	for _, w := range weaknesses {
		c := found[w.ID]
		if c == nil {
			continue
		}
		w.Calls, w.Tests = c.Calls, c.Tests
		switch w.ID {
		case "uncounted":
			w.Meaning = fmt.Sprintf(w.Meaning, strings.Join(names[never], ", "))
		case "counted_short":
			w.Meaning = fmt.Sprintf(w.Meaning, strings.Join(names[short], ", "))
			if factor := shortFactor(results); factor > 0 {
				w.Meaning += fmt.Sprintf(" It stopped at %s the cap.", times(factor*100))
			}
		}
		out = append(out, w)
	}
	return out
}

// shortFactor is how many times the cap was billed when a gateway that counts too little
// began to refuse, or 0. A burst does not show it, since its calls race as well.
func shortFactor(results []result) float64 {
	factor := 0.0
	for _, r := range results {
		if r.Scenario != runner.Burst && evidenceOf(r).state == short {
			factor = max(factor, math.Round(r.UsablePct/10)/10)
		}
	}
	return factor
}

// yourSize takes from the bills what the estimate for another budget needs.
func yourSize(results []result) size4you {
	size := size4you{Uncounted: []string{}, ShortFactor: shortFactor(results)}
	for _, k := range kinds(results) {
		if k.State == never {
			size.Uncounted = append(size.Uncounted, k.Name)
		}
	}
	size.LastCall = slices.ContainsFunc(causes(results), func(c cause) bool { return c.ID == runner.LastCall })
	for _, r := range results {
		if r.Scenario != runner.Burst || parallelOf(r).State == open {
			continue
		}
		size.RaceMeasured = true
		wave, raced := splitCalls(r).wave, 0
		for _, b := range r.Bill {
			if b.Past == runner.InFlight && b.Seq < wave {
				raced++
			}
		}
		if tooMany := wave - room(r); tooMany > 0 {
			size.RaceShare = max(size.RaceShare, min(1, float64(raced)/float64(tooMany))) // retries can make it more
		}
	}
	return size
}

// fix is one change for all weaknesses. A call reserves the most it can cost before it is
// forwarded, and the real cost takes the place of the reservation when it ends.
var fix = []codeLine{
	{"worst = input_tokens * in_price", "The most this call can cost.", nil},
	{"      + n * max_tokens * out_price", "n is the number of answers. Set max_tokens if the client did not.", nil},
	{"worst = worst * (1 + own_retries)", "Every retry of yours can be billed as well.", nil},
	{"atomic:", "One step for all instances, for example in the database.", []string{runner.InFlight}},
	{"    if spent + reserved + worst > cap: refuse", "Check what this call can cost, not only what is spent.", []string{runner.InFlight, runner.LastCall}},
	{"    reserved += worst", "The next call sees this one before it is billed.", []string{runner.InFlight}},
	{"    remember(call, worst, now + time_limit)", "If this process dies, a reservation past its limit counts as spent.", nil},
	{"", "", nil},
	{"cost = worst", "Unless the provider says otherwise.", []string{"uncounted", "counted_short"}},
	{"try:", "", nil},
	{"    answer = forward(call)", "Ask for usage in streams, and read a stream to its end.", nil},
	{"    if provider_refused(answer): cost = 0", "Only a clear refusal is free. A timeout is not.", nil},
	{"    elif usage_is_complete(answer):", "Missing, broken or cut off: the worst case stays.", []string{"uncounted"}},
	{"        cost = price(usage) + worst_of_failed_tries", "At the prices of the provider, cached tokens too.", []string{"counted_short"}},
	{"finally:", "Always: also after an error, or when the client has left.", []string{"uncounted"}},
	{"    atomic:", "Now, and not in a later batch.", []string{"counted_short"}},
	{"        if still_remembered(call):", "Its time limit may have settled it already.", nil},
	{"            reserved -= worst", "", nil},
	{"            spent += cost", "", nil},
}

func codeFor(found []cause) []codeLine {
	out := []codeLine{}
	if len(found) == 0 {
		return out
	}
	for _, l := range fix {
		marks := []string{}
		for _, id := range l.For {
			if slices.ContainsFunc(found, func(c cause) bool { return c.ID == id }) {
				marks = append(marks, id)
			}
		}
		out = append(out, codeLine{l.Text, l.Note, marks})
	}
	return out
}

// priceOf is the price of one call, or nil when the calls were not all of one size.
func priceOf(results []result) *price {
	var one *price
	for _, r := range results {
		p := r.Provider
		if p.Requests == 0 || p.Foreign > 0 {
			continue
		}
		if p.InputTokens%p.Requests != 0 || p.OutputTokens%p.Requests != 0 ||
			slices.ContainsFunc(r.Bill, func(b runner.Billed) bool { return b.Cost != r.Bill[0].Cost }) {
			return nil
		}
		in, out := p.InputTokens/p.Requests, p.OutputTokens/p.Requests
		inRate, outRate := money.Mul(p.Config.InputRate, 1_000_000), money.Mul(p.Config.OutputRate, 1_000_000)
		cost := money.Add(money.Mul(p.Config.InputRate, in), money.Mul(p.Config.OutputRate, out))
		this := price{in, out, usd(inRate), usd(outRate),
			fmt.Sprintf("One call = %s input tokens at %s and %s output tokens at %s per million = %s", thousands(in), inRate, thousands(out), outRate, cost)}
		if one != nil && *one != this {
			return nil
		}
		one = &this
	}
	return one
}

func thousands(n int64) string {
	text := strconv.FormatInt(n, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// times prints a percentage as a factor, such as "3.5 times".
func times(pct float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(pct/100, 'f', 1, 64), ".0") + " times"
}
