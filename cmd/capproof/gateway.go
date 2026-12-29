package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	startWait = 60 * time.Second
	stopWait  = 10 * time.Second
)

// tail keeps the end of a gateway's output, for when it does not start.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - 2000; extra > 0 {
		t.buf = append([]byte(nil), t.buf[extra:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return printable(string(t.buf))
}

// gateway is the process under test. It is started again for every scenario, because
// each one needs an unused budget.
type gateway struct {
	cmd    *exec.Cmd
	target string
	out    *tail
	exited chan struct{}
}

// answers reports whether an HTTP server is there. Any status will do.
func answers(ctx context.Context, target string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false
	}
	resp, err := direct.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// direct ignores proxy settings and redirects, and opens a new connection each time.
var direct = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func startGateway(ctx context.Context, args, env []string, target string) (*gateway, error) {
	if answers(ctx, target) {
		return nil, fmt.Errorf("something already answers at %s, so the test could measure the wrong gateway; stop it first", target)
	}
	g := &gateway{cmd: exec.Command(args[0], args[1:]...), target: target, out: &tail{}, exited: make(chan struct{})}
	g.cmd.Env = append(os.Environ(), env...)
	g.cmd.Stdout, g.cmd.Stderr = g.out, g.out
	g.cmd.WaitDelay = stopWait // a grandchild may keep the output open
	ownGroup(g.cmd)
	if err := g.cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting the gateway: %w", err)
	}
	go func() { _ = g.cmd.Wait(); close(g.exited) }()

	deadline := time.After(startWait)
	for !answers(ctx, target) {
		select {
		case <-g.exited:
			return nil, fmt.Errorf("the gateway stopped before it answered at %s\n%s", target, g.out)
		case <-ctx.Done():
			g.stop()
			return nil, ctx.Err()
		case <-deadline:
			g.stop()
			return nil, fmt.Errorf("the gateway did not answer at %s within %s; is -target its address?\n%s", target, startWait, g.out)
		case <-time.After(100 * time.Millisecond):
		}
	}
	return g, nil
}

// stop ends the gateway and everything it started, and waits for its port.
func (g *gateway) stop() error {
	killTree(g.cmd, g.exited)
	<-g.exited
	for end := time.Now().Add(stopWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if !answers(context.Background(), g.target) {
			return nil
		}
	}
	return fmt.Errorf("the gateway still answers at %s after it was stopped, so its budget would not be fresh", g.target)
}

// newKey runs the user's command, which prints a key with an unused budget.
func newKey(ctx context.Context, line string, env []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	cmd := shell(ctx, line)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("-key-cmd failed: %w\n%s", err, printable(string(exit.Stderr)))
		}
		return "", fmt.Errorf("-key-cmd failed: %w", err)
	}
	key := strings.TrimSpace(string(raw))
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("-key-cmd must print one line, the key")
	}
	return key, nil
}
