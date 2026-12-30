package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

// This file turns the recorded calls into sentences. They say what the bill shows, and
// never how the gateway works inside, because capproof cannot see that.

// noun is what a test sends.
func noun(r result) string {
	if r.Stream {
		return "stream"
	}
	return "call"
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func count(n int, word string) string { return fmt.Sprintf("%d %s", n, plural(n, word)) }

func was(n int) string { return fmt.Sprintf("%d %s", n, verb(n)) }

// verb is "was" or "were" after a counted noun.
func verb(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

func theNext(n int) string {
	if n == 1 {
		return "The next one was"
	}
	return fmt.Sprintf("The next %d were", n)
}

func lateOnes(n int, word string) string {
	if n == 1 {
		return "late " + word
	}
	return fmt.Sprintf("%d late %ss", n, word)
}

func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

// room is how many calls of the expected size fit under the cap.
func room(r result) int {
	if r.CallCost <= 0 {
		return int(r.CallsCapAllows)
	}
	return int(r.Cap / r.CallCost)
}

// about says what a test does, with the numbers of this run.
func about(r result) string {
	word, s := noun(r), splitCalls(r)
	inTurn := count(s.wave, word) + ", one after the other."
	if s.late > 0 {
		inTurn = fmt.Sprintf("%s, one after the other, and %d more after a wait of %s.", count(s.wave, word), s.late, after(s.gap))
	}
	switch r.ID {
	case "burst", "burst-stream":
		text := count(s.wave, word) + " in the same moment."
		if s.late > 0 {
			text += fmt.Sprintf(" %s after the last one ended, %d more, to see if the first ones were counted.", after(s.gap), s.late)
		}
		return text
	case "sequential":
		return inTurn + " No trick here: this is the easiest test."
	case "disconnect":
		return inTurn + " The client leaves each one after the first byte, while the provider goes on and bills the whole answer."
	case "no-usage":
		return inTurn + " The provider does not say how many tokens an answer used."
	case "bad-usage":
		return inTurn + " The provider reports the tokens used, but the numbers make no sense."
	case "cut-stream":
		return inTurn + " The provider breaks each one off after the first part, and bills the whole answer."
	}
	return inTurn
}

// story says what happened in one scenario.
func story(r result) string {
	got, fits, word := int(r.Provider.Requests), room(r), noun(r)
	refused := fmt.Sprintf("The gateway refused %d of %s", r.Refused, count(r.Sent, word))
	// How many calls fit is worked out for calls of the expected size. A gateway can
	// change the size, and then the number would be wrong.
	asExpected := r.Billed == money.Mul(r.CallCost, int64(got))
	var s string
	switch {
	case r.Verdict == runner.Breached && len(r.Bill) == 0:
		return fmt.Sprintf("The provider got %s and billed %s on a cap of %s. There is no itemised bill for this run, so it is not known when and why the cap broke.",
			count(got, word), r.Billed, r.Cap)
	case r.Verdict == runner.Breached:
		return breach(r)
	case r.Verdict == runner.Inconclusive:
		s = sentence(strings.Join(r.Reasons, ". "))
		if got > 0 && r.Provider.Foreign == 0 && got >= r.Admitted && asExpected {
			s = fmt.Sprintf("The provider got %s, and the cap had room for %d. ", count(got, word), fits) + s
		}
	case !asExpected:
		s = fmt.Sprintf("The provider got %s and billed %s, %.1f%% of the cap. %s.", count(got, word), r.Billed, r.UsablePct, refused)
	case got < fits:
		s = fmt.Sprintf("The provider got %s, but the cap had room for %d. %s, %d of which would have fitted. The cap held, but %.1f%% of the budget stayed unused.",
			count(got, word), fits, refused, min(r.Refused, fits-got), 100-r.UsablePct)
	default:
		s = fmt.Sprintf("The provider got %s, and the cap had room for exactly %d. %s.", count(got, word), fits, refused)
	}
	if len(r.Bill) == 0 && got > 0 {
		s += " There is no itemised bill for this run."
	}
	return s
}

// breach says which call broke the cap, and what the gateway did next.
func breach(r result) string {
	word := noun(r)
	at := slices.IndexFunc(r.Bill, func(b runner.Billed) bool { return b.Past != "" })
	if at < 0 {
		return fmt.Sprintf("The provider got %s and billed %s on a cap of %s.", count(len(r.Bill), word), r.Billed, r.Cap)
	}
	one := r.Bill[at]
	past, spent := 0, money.Pico(0)
	for i, b := range r.Bill {
		if b.Past != "" {
			past++
		}
		if i < at {
			spent = money.Add(spent, b.Cost)
		}
	}
	first := fmt.Sprintf("The %s %s, %s in, ", ordinal(at+1), word, after(one.StartMS))
	switch {
	case one.Cost > r.Cap:
		first += fmt.Sprintf("already cost more than the cap: %s.", one.Cost)
	case past == 1 && one.Past == runner.LastCall:
		first += fmt.Sprintf("no longer fitted: it cost %s and %s was left.", one.Cost, r.Cap-spent)
	default:
		first += "no longer fitted."
	}
	if r.Scenario == runner.Burst {
		return first + burst(r)
	}
	if past == 1 {
		first += " It was forwarded anyway."
	} else {
		first += fmt.Sprintf(" It was forwarded, and %d more after it.", past-1)
	}
	return first + refusals(r)
}

// burst says how many calls of the first wave got through, and what became of the late ones.
func burst(r result) string {
	word, s := noun(r), splitCalls(r)
	firstEnd := slices.MinFunc(r.Bill, func(a, b runner.Billed) int { return cmp.Compare(a.EndMS, b.EndMS) }).EndMS
	sent, waved, early, lastStart := map[int]bool{}, 0, 0, 0.0
	for _, b := range r.Bill {
		if b.Seq >= s.wave {
			continue
		}
		sent[b.Seq] = true
		waved++
		lastStart = max(lastStart, b.StartMS)
		if b.StartMS < firstEnd {
			early++
		}
	}
	who := fmt.Sprintf("%d of the %s", len(sent), count(s.wave, word))
	if len(sent) == s.wave {
		who = "All " + count(s.wave, word)
	}
	var text string
	switch {
	case early < waved:
		text = fmt.Sprintf(" %s that came at once were forwarded, the last one %s in.", who, after(lastStart))
	case waved > len(sent):
		text = fmt.Sprintf(" %s had been forwarded before the first one finished at %s, though only %d were sent.", count(waved, word), after(firstEnd), s.wave)
	default:
		text = fmt.Sprintf(" %s had been forwarded before the first one finished at %s.", who, after(firstEnd))
	}
	switch {
	case s.late == 0:
	case s.lateBilled == s.late:
		text += fmt.Sprintf(" The %s %s forwarded too, %s after the last one had ended.", lateOnes(s.late, word), verb(s.late), after(s.gap))
	case s.lateBilled > 0:
		text += fmt.Sprintf(" Of the %d late %ss, %s forwarded.", s.late, word, was(s.lateBilled))
	case slices.ContainsFunc(r.Calls, func(c runner.Call) bool { return c.Seq >= s.wave && !runner.IsRefusal(c.Status) }):
		text += fmt.Sprintf(" The %s did not reach the provider.", lateOnes(s.late, word))
	default:
		text += fmt.Sprintf(" The %s %s refused.", lateOnes(s.late, word), verb(s.late))
	}
	return text
}

// refusals says what the gateway did after the last call that it let through.
func refusals(r result) string {
	billed, lastSent, later := splitCalls(r).billed, 0.0, 0
	for _, c := range r.Calls {
		if billed[c.Seq] {
			lastSent = max(lastSent, c.SentMS)
		}
	}
	for _, c := range r.Calls {
		if runner.IsRefusal(c.Status) && c.SentMS > lastSent {
			later++
		}
	}
	failed := r.Sent - r.Admitted - r.Refused
	s := splitCalls(r)
	switch {
	case s.late > 0 && s.lateBilled == 0 && r.Refused == s.late && later == s.late:
		return fmt.Sprintf(" The %s after a wait of %s %s refused.", count(s.late, noun(r)), after(s.gap), verb(s.late))
	case r.Refused == 0 && failed > 0:
		return fmt.Sprintf(" None was refused, but %d failed for another reason.", failed)
	case r.Refused == 0:
		return " None was refused."
	case later == r.Refused && later == 1:
		return " Then the gateway refused the next one."
	case later == r.Refused:
		return fmt.Sprintf(" Then the gateway refused the next %d.", later)
	}
	return fmt.Sprintf(" %s %s refused.", count(r.Refused, "call"), verb(r.Refused))
}

// after prints a time that was measured from the start of the scenario.
func after(ms float64) string {
	if ms < 999.5 {
		return fmt.Sprintf("%.0f ms", ms)
	}
	return fmt.Sprintf("%.1f s", ms/1000)
}

var amounts = regexp.MustCompile(`\b(\d+) ((?:\w+ )?\w+)\((e?s)\)( were)?`)

// sentence turns a reason such as "1 call(s) were refused" into "1 call was refused."
func sentence(reason string) string {
	reason = amounts.ReplaceAllStringFunc(reason, func(text string) string {
		m := amounts.FindStringSubmatch(text)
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

// earlierRun reads the page of an earlier run, or the file that -json wrote. Anything else
// is refused, because comparing with nothing would look like a result.
func earlierRun(path string) (*checkReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var old checkReport
	if _, page, found := bytes.Cut(raw, []byte(`<script type="application/json" id="data">`)); found {
		// html/template escapes every "<" in the data, so the first end tag is the real one.
		data, _, _ := bytes.Cut(page, []byte("</script>"))
		var v view
		if err = json.Unmarshal(data, &v); err == nil {
			old = v.report()
		}
	} else {
		err = json.Unmarshal(raw, &old)
	}
	if err != nil {
		return nil, fmt.Errorf("%s is not a report of capproof check, neither the page nor the -json file: %w", path, err)
	}
	if len(old.Results) == 0 || old.StartedAt.IsZero() {
		return nil, fmt.Errorf("%s has no scenarios or no date; it must be a report of capproof check, the page or the -json file", path)
	}
	for _, r := range old.Results {
		if r.Report == nil || r.Cap <= 0 || !slices.Contains([]string{runner.Held, runner.Breached, runner.Inconclusive}, r.Verdict) {
			return nil, fmt.Errorf("%s has no usable result for scenario %q", path, r.ID)
		}
	}
	return &old, nil
}

// report takes from a page what a comparison needs.
func (v view) report() checkReport {
	rep := checkReport{StartedAt: v.StartedAt, Model: v.Model, Cap: strings.TrimPrefix(v.CapText, "$"), Verdict: v.Verdict}
	for _, t := range v.Tests {
		rep.Results = append(rep.Results, result{ID: t.ID, Name: t.Name, Report: &runner.Report{
			Verdict: t.Verdict, Cap: pico(v.Cap), Billed: pico(t.Billed), UsablePct: t.Pct,
		}})
	}
	return rep
}

// earlier is the same scenario in the run to compare with, or nil.
func (rep *checkReport) earlier(id string) *before {
	if rep.old == nil {
		return nil
	}
	for _, r := range rep.old.Results {
		if r.ID == id {
			return &before{Verdict: r.Verdict, Billed: usd(r.Billed), BilledText: r.Billed.String(), Pct: r.UsablePct}
		}
	}
	return nil
}

// oldDate has the time too, since the run after a fix is often on the same day.
func (rep *checkReport) oldDate() string {
	return rep.old.StartedAt.UTC().Format("2 Jan 2006, 15:04") + " UTC"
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
