package main

import (
	"strings"
	"testing"
)

// The demo is the first thing a visitor runs, so it must keep telling the two apart.
func TestDemoTellsTheGatewaysApart(t *testing.T) {
	var out strings.Builder
	if err := runDemo(&out); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "naive  ") && !strings.HasSuffix(line, "BREACHED") ||
			strings.HasPrefix(line, "strict  ") && !strings.HasSuffix(line, "HELD") {
			t.Errorf("wrong verdict: %s", line)
		}
	}
	if n := strings.Count(out.String(), "BREACHED") + strings.Count(out.String(), "HELD"); n != 2*len(demoFaults) {
		t.Errorf("%d verdicts, want %d\n%s", n, 2*len(demoFaults), out.String())
	}
}
