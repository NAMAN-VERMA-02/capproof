package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// This file turns the recorded calls into sentences. They say what the bill shows, and
// never how the gateway works inside, because capproof cannot see that.

// story says what happened in one scenario.
func story(r result) string {
	got, fits := r.Provider.Requests, r.CallsCapAllows
	refused := fmt.Sprintf("The gateway refused %d of %s", r.Sent-r.Admitted, calls(r.Sent))
	// How many calls fit is worked out for calls of the expected size. A gateway can
	// change the size, and then the number would be wrong.
	asExpected := r.Billed == money.Mul(r.CallCost, got)
	var s string
	switch {
	case r.Verdict == runner.Breached && len(r.Bill) == 0:
		return fmt.Sprintf("The provider got %s and billed %s on a cap of %s. There is no itemised bill for this run, so it is not known when and why the cap broke.",
			calls(int(got)), r.Billed, r.Cap)
	case r.Verdict == runner.Breached:
		return breach(r)
	case r.Verdict == runner.Inconclusive:
		s = sentence(strings.Join(r.Reasons, ". "))
		if got > 0 && r.Provider.Foreign == 0 && got >= int64(r.Admitted) && asExpected {
			s = fmt.Sprintf("The provider got %s, and the cap had room for %d. ", calls(int(got)), fits) + s
		}
	case !asExpected:
		s = fmt.Sprintf("The provider got %s and billed %s, %.1f%% of the cap. %s.", calls(int(got)), r.Billed, r.UsablePct, refused)
	case got < fits:
		s = fmt.Sprintf("The provider got %s, but the cap had room for %d. %s, %d of which would have fitted. The cap held, but %.1f%% of the budget stayed unused.",
			calls(int(got)), fits, refused, fits-got, 100-r.UsablePct)
	default:
		s = fmt.Sprintf("The provider got %s, and the cap had room for exactly %d. %s.", calls(int(got)), fits, refused)
	}
	if len(r.Bill) == 0 && got > 0 {
		s += " There is no itemised bill for this run."
	}
	return s
}

// breach says when and how the bill went over the cap. The bill is in the order in
// which the calls arrived, so the calls that fitted come first.
func breach(r result) string {
	firstEnd := slices.MinFunc(r.Bill, func(a, b runner.Billed) int { return cmp.Compare(a.EndMS, b.EndMS) }).EndMS
	n, early, wave := map[string]int{}, 0, map[int]bool{}
	var spent, left money.Pico
	for _, b := range r.Bill {
		n[b.Past]++
		if b.StartMS < firstEnd {
			early++
			wave[b.Seq] = true
		}
		if b.Past == "" {
			spent = money.Add(spent, b.Cost)
		}
	}
	fits := n[""]
	left = r.Cap - spent

	var s []string
	switch {
	case fits == 0:
		s = append(s, fmt.Sprintf("The first call alone cost %s, more than the whole cap.", r.Bill[0].Cost))
	case early > fits:
		all := ""
		if r.Scenario == runner.Burst && early == r.Concurrency && len(wave) == early { // each one once
			all = "all "
		}
		s = append(s, fmt.Sprintf("The provider got %s%s before it had finished the first one, %s in.", all, calls(early), after(firstEnd)))
		over := ""
		if r.CapReachedMS != nil {
			over = fmt.Sprintf(", and the bill was over it after %s", after(*r.CapReachedMS))
		}
		s = append(s, fmt.Sprintf("The cap had room for %d%s.", fits, over))
	default:
		s = append(s, fmt.Sprintf("The cap had room for %s.", calls(fits)))
		if n[runner.LastCall] > 0 && n[runner.Uncounted] == 0 { // always the first one that did not fit
			s = append(s, fmt.Sprintf("The next one was let through with %s left, although it cost %s.", left, r.Bill[fits].Cost))
		}
		if n[runner.InFlight] > 0 {
			s = append(s, fmt.Sprintf("%d more went through while earlier ones were still being billed.", n[runner.InFlight]))
		}
	}
	if n[runner.Uncounted] > 0 {
		s = append(s, uncounted(r, n[runner.Uncounted]))
	}
	return strings.Join(s, " ")
}

// uncounted describes the calls that came after finished calls alone had used up the cap.
func uncounted(r result, more int) string {
	byEnd := slices.SortedStableFunc(slices.Values(r.Bill), func(a, b runner.Billed) int { return cmp.Compare(a.EndMS, b.EndMS) })
	var spent money.Pico
	finished := 0
	for finished < len(byEnd) && spent < r.Cap {
		spent = money.Add(spent, byEnd[finished].Cost)
		finished++
	}
	forwarded := "1 more was forwarded, "
	if more > 1 {
		forwarded = fmt.Sprintf("%d more were forwarded, the last one ", more)
	}
	return fmt.Sprintf("After %s, %d finished call%s had used up the cap, but %s%s in: the gateway counted too late or not at all.",
		after(byEnd[finished-1].EndMS), finished, plural(finished), forwarded, after(r.Bill[len(r.Bill)-1].StartMS))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func calls(n int) string { return fmt.Sprintf("%d call%s", n, plural(n)) }

// after prints a time that was measured from the start of the scenario.
func after(ms float64) string {
	if ms < 999.5 {
		return fmt.Sprintf("%.0f ms", ms)
	}
	return fmt.Sprintf("%.1f s", ms/1000)
}

var counted = regexp.MustCompile(`\b(\d+) ((?:\w+ )?\w+)\((e?s)\)( were)?`)

// sentence turns a reason such as "1 call(s) were refused" into "1 call was refused."
func sentence(reason string) string {
	reason = counted.ReplaceAllStringFunc(reason, func(text string) string {
		m := counted.FindStringSubmatch(text)
		if m[1] == "1" {
			return m[1] + " " + m[2] + strings.Replace(m[4], "were", "was", 1)
		}
		return m[1] + " " + m[2] + m[3] + m[4]
	})
	if reason == "" {
		return "This test could not be judged."
	}
	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}

// weaknesses explains every reason that runner gives. The first sentence of a fix also
// goes to the terminal, so it has to make sense alone.
var weaknesses = []cause{
	{
		ID:      runner.InFlight,
		Title:   "Calls get through while others are still running",
		Meaning: "A call arrived while earlier ones were still running. Together they cost more than the cap had left, and it was forwarded anyway.",
		Fix:     "Reserve the worst case of a call before you forward it. That is its input plus max_tokens, so set max_tokens if the client did not. Reserve in one atomic step for all instances, and swap in the real cost at the end.",
		Code: `worst = input_tokens * in_price + max_tokens * out_price
atomic:
    if spent + reserved + worst > cap: refuse
    reserved += worst
answer = forward(call)
atomic:
    reserved -= worst
    spent += real cost, or worst if unknown`,
	},
	{
		ID:      runner.Uncounted,
		Title:   "Finished calls are counted too late or not at all",
		Meaning: "Finished calls alone had already used up the cap when another call arrived, and it was forwarded anyway.",
		Fix:     "Count the worst case when the real cost is unknown. Usage can be missing or broken, a stream cut, a client gone. Count when the call ends, not in a later batch, and ask the provider for usage in streams.",
		Code: `# when a call ends: complete, cut, failed or abandoned
if provider_refused_it: cost = 0
elif usage_is_complete: cost = price(usage)
else:                   cost = worst  # as reserved before
atomic:
    reserved -= worst
    spent += cost`,
	},
	{
		ID:      runner.LastCall,
		Title:   "The last call does not fit, but gets through",
		Meaning: "Some budget was left when a call arrived, but less than the call cost. It was forwarded anyway.",
		Fix:     "Refuse a call whose worst case does not fit into what is left. Reserve that amount before you forward the call, so that calls at the same moment see it too.",
		Code: `# too late: the next call can still go over the cap
if spent >= cap: refuse
# in time: the worst case of this call has to fit
worst = input_tokens * in_price + max_tokens * out_price
if spent + reserved + worst > cap: refuse`,
	},
}

// causes lists the weaknesses that the bills show, the most expensive one first. An
// inconclusive scenario is left out, since its bill may not belong to this run.
func causes(results []result) []cause {
	out := []cause{}
	for _, c := range weaknesses {
		var cost money.Pico
		for _, r := range results {
			if r.Verdict == runner.Inconclusive {
				continue
			}
			for _, b := range r.Bill {
				if b.Past != c.ID {
					continue
				}
				c.Calls++
				cost = money.Add(cost, b.Cost)
				if !slices.Contains(c.Tests, r.Name) {
					c.Tests = append(c.Tests, r.Name)
				}
			}
		}
		if c.Calls == 0 {
			continue
		}
		c.Cost = usd(cost)
		if c.ID == runner.LastCall && slices.ContainsFunc(out, func(c cause) bool { return c.ID == runner.InFlight }) {
			c.Fix = "Refuse a call whose worst case does not fit into what is left. The same reservation that stops parallel calls does this. It is one change, not two."
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b cause) int { return cmp.Compare(b.Cost, a.Cost) })
	return out
}

// yourSize takes from the bills what the estimate for another budget needs.
func yourSize(results []result) size4you {
	size := size4you{Uncounted: []string{}}
	for _, r := range results {
		if r.Verdict == runner.Inconclusive {
			continue
		}
		fits, raced, late := 0, 0, false
		for _, b := range r.Bill {
			switch {
			case b.Past == "":
				fits++
			case b.Past == runner.Uncounted:
				late = true
			case b.Past == runner.InFlight && b.Seq < r.Concurrency: // the first wave has the lowest numbers
				raced++
			}
		}
		if tooMany := r.Concurrency - fits; r.Scenario == runner.Burst && tooMany > 0 {
			size.RaceShare = max(size.RaceShare, min(1, float64(raced)/float64(tooMany))) // retries can make it more
		}
		if late {
			size.Uncounted = append(size.Uncounted, r.Name)
		}
	}
	return size
}

// earlierRun reads a report that -json wrote. Other JSON is refused, because comparing
// with nothing would look like a result.
func earlierRun(path string) (*checkReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var old checkReport
	if err := json.Unmarshal(raw, &old); err != nil {
		return nil, fmt.Errorf("%s is not a report that capproof check -json wrote: %w", path, err)
	}
	if len(old.Results) == 0 || old.StartedAt.IsZero() {
		return nil, fmt.Errorf("%s has no scenarios or no date; it must be a report that capproof check -json wrote", path)
	}
	for _, r := range old.Results {
		if r.Report == nil || r.Cap <= 0 || !slices.Contains([]string{runner.Held, runner.Breached, runner.Inconclusive}, r.Verdict) {
			return nil, fmt.Errorf("%s has no usable result for scenario %q", path, r.ID)
		}
	}
	return &old, nil
}

// earlier is the same scenario in the run to compare with, or nil.
func (rep *checkReport) earlier(id string) *before {
	if rep.old == nil {
		return nil
	}
	for _, r := range rep.old.Results {
		if r.ID == id {
			return &before{Verdict: r.Verdict, Billed: usd(r.Billed), Pct: r.UsablePct}
		}
	}
	return nil
}

// oldDate has the time too, since the run after a fix is often on the same day.
func (rep *checkReport) oldDate() string {
	return rep.old.StartedAt.UTC().Format("2006-01-02 15:04 UTC")
}

// unlike says why the percentages of the two runs are not like for like, if so.
func (rep *checkReport) unlike() string {
	var used []string
	if limit := rep.old.Results[0].Cap.String(); limit != "$"+rep.Cap {
		used = append(used, "a "+limit+" cap")
	}
	if rep.old.Model != rep.Model {
		used = append(used, fmt.Sprintf("the model %q", rep.old.Model))
	}
	if used == nil {
		return ""
	}
	return "That run used " + strings.Join(used, " and ") + ", so the percentages are not like for like."
}

// changes compares this run with the earlier one, for the terminal.
func (rep *checkReport) changes() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Compared with the run of %s:\n", rep.oldDate())
	same := 0
	var added []string
	for _, r := range rep.Results {
		was := rep.earlier(r.ID)
		if was == nil {
			added = append(added, r.ID)
			continue
		}
		from, to := fmt.Sprintf("%.1f%%", was.Pct), fmt.Sprintf("%.1f%%", r.UsablePct)
		verdict := was.Verdict + " -> " + r.Verdict
		if was.Verdict == r.Verdict {
			verdict = "still " + r.Verdict
			if from == to {
				same++
				continue
			}
		}
		fmt.Fprintf(&b, "  %s: %s -> %s, %s\n", r.ID, from, to, verdict)
	}
	if same > 0 && same+len(added) == len(rep.Results) {
		fmt.Fprintln(&b, "  nothing changed")
	}
	if added != nil {
		fmt.Fprintf(&b, "  not in that run: %s\n", strings.Join(added, ", "))
	}
	if note := rep.unlike(); note != "" {
		fmt.Fprintf(&b, "  %s\n", note)
	}
	return b.String()
}
