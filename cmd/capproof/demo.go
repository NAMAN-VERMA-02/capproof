package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"

	"github.com/NAMAN-VERMA-02/capproof/internal/control"
	"github.com/NAMAN-VERMA-02/capproof/internal/mock"
	"github.com/NAMAN-VERMA-02/capproof/internal/money"
	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

const demoCap = "0.0045" // fits 9 of the demo's calls

var demoFaults = []struct {
	name string
	o    runner.Options
}{
	{"30 calls at once", runner.Options{Scenario: runner.Burst, Requests: 30}},
	{"client drops every stream", runner.Options{Scenario: runner.Disconnect, Requests: 20}},
	{"provider leaves out usage", runner.Options{Scenario: runner.Sequential, Requests: 20, Mock: json.RawMessage(`{"usage":"omit"}`)}},
}

// runDemo breaks two built-in gateways in one process: no keys, no other servers.
func runDemo(w io.Writer) error {
	limit, err := money.ParseUSD(demoCap)
	if err != nil {
		return err
	}
	cfg := mock.DefaultConfig()
	cfg.LatencyMS = 200
	provider, err := mock.New(cfg)
	if err != nil {
		return err
	}
	provider.OracleToken = "demo"
	upstream, stop, err := listen(provider.Handler())
	if err != nil {
		return err
	}
	defer stop()

	fmt.Fprintf(w, "Cap $%s. A fake provider keeps its own bill.\n\n", demoCap)
	fmt.Fprintf(w, "%-8s %-27s %8s %11s %9s   %s\n", "gateway", "what goes wrong", "calls", "billed", "of cap", "verdict")
	for _, mode := range []string{control.Naive, control.Strict} {
		for _, f := range demoFaults {
			gw, err := control.New(mode, upstream, limit, cfg.InputRate, cfg.OutputRate) // a fresh budget each time
			if err != nil {
				return err
			}
			target, stop, err := listen(gw)
			if err != nil {
				return err
			}
			o := f.o
			o.Target, o.Oracle, o.OracleToken, o.Cap = target, upstream, provider.OracleToken, limit
			rep, err := runner.Run(context.Background(), o)
			stop()
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "%-8s %-27s %8d %11s %8.1f%%   %s\n", mode, f.name, rep.Provider.Requests, rep.Billed, rep.UsablePct, rep.Verdict)
		}
	}
	fmt.Fprint(w, "\nnaive adds up spend after each answer. strict holds the worst-case cost before forwarding.\n"+
		"Test your own gateway: capproof check -h\n")
	return nil
}

// listen serves h on a free loopback port.
func listen(h http.Handler) (url string, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	return "http://" + ln.Addr().String(), func() { srv.Close() }, nil
}
