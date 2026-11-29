package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/history"
	"github.com/ziyiyang2000/pingboard/internal/probe"
)

type env struct {
	app            *App
	stdout, stderr *bytes.Buffer
	dir            string
	clock          time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, dir: t.TempDir(), clock: time.Now().UTC()}
	e.app = &App{
		Stdout:  e.stdout,
		Stderr:  e.stderr,
		Checker: probe.New("test"),
		Now:     func() time.Time { return e.clock },
		Sleep: func(_ context.Context, d time.Duration) error {
			e.clock = e.clock.Add(d)
			return nil
		},
	}
	return e
}

func (e *env) write(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(e.dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func servers(t *testing.T) (up, down string) {
	t.Helper()
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "healthy") }))
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	t.Cleanup(ok.Close)
	t.Cleanup(bad.Close)
	return ok.URL, bad.URL
}

func cfg(up, down string) string {
	return `title: Test status
defaults:
  timeout: 2s
  interval: 10s
targets:
  - name: web
    url: ` + up + `
    tags: [prod]
    expect:
      body_contains: healthy
  - name: broken
    url: ` + down + `
`
}

func TestVersionAndHelp(t *testing.T) {
	e := newEnv(t)
	if code := e.app.Run(context.Background(), []string{"version"}); code != ExitOK || !strings.Contains(e.stdout.String(), "pingboard dev") {
		t.Fatalf("version: code=%d out=%q", code, e.stdout)
	}
	if code := e.app.Run(context.Background(), []string{"help"}); code != ExitOK || !strings.Contains(e.stdout.String(), "Usage:") {
		t.Fatalf("help: code=%d", code)
	}
}

func TestNoArgsAndUnknownCommand(t *testing.T) {
	e := newEnv(t)
	if code := e.app.Run(context.Background(), nil); code != ExitUsage {
		t.Errorf("no args code = %d", code)
	}
	if code := e.app.Run(context.Background(), []string{"launch"}); code != ExitUsage || !strings.Contains(e.stderr.String(), `unknown command "launch"`) {
		t.Errorf("unknown command code = %d, stderr %q", code, e.stderr)
	}
}

func TestCheckExitCodes(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	path := e.write(t, "c.yaml", cfg(up, down))

	if code := e.app.Run(context.Background(), []string{"check", "-c", path}); code != ExitFailing {
		t.Fatalf("expected failing exit when a target is down, got %d\n%s", code, e.stdout)
	}
	out := e.stdout.String()
	if !strings.Contains(out, "web") || !strings.Contains(out, "unexpected status 500") || !strings.Contains(out, "Overall: DOWN") {
		t.Errorf("check output:\n%s", out)
	}

	e.stdout.Reset()
	if code := e.app.Run(context.Background(), []string{"check", "-c", path, "--tag", "prod", "--format", "json"}); code != ExitOK {
		t.Fatalf("expected OK for healthy tag, got %d", code)
	}
	if !strings.Contains(e.stdout.String(), `"overall": "up"`) {
		t.Errorf("json output:\n%s", e.stdout)
	}
}

func TestCheckUsageErrors(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	path := e.write(t, "c.yaml", cfg(up, down))
	cases := [][]string{
		{"check"},
		{"check", "-c", path, "--tag", "nope"},
		{"check", "-c", path, "--format", "xml"},
		{"check", "-c", path, "extra"},
		{"check", "--bogus"},
	}
	for _, args := range cases {
		if code := e.app.Run(context.Background(), args); code != ExitUsage {
			t.Errorf("%v: code = %d want %d", args, code, ExitUsage)
		}
	}
}

func TestValidate(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	good := e.write(t, "good.yaml", cfg(up, down))
	if code := e.app.Run(context.Background(), []string{"validate", "--config", good}); code != ExitOK || !strings.Contains(e.stdout.String(), "config OK: 2 target(s)") {
		t.Fatalf("validate good: code=%d out=%s", code, e.stdout)
	}
	bad := e.write(t, "bad.yaml", "targets:\n  - name: x\n    url: nope\n")
	if code := e.app.Run(context.Background(), []string{"validate", "-c", bad}); code != ExitFailing || !strings.Contains(e.stderr.String(), "absolute http(s) URL") {
		t.Fatalf("validate bad: code=%d err=%s", code, e.stderr)
	}
}

func TestRunWritesHistoryAndPages(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	path := e.write(t, "c.yaml", cfg(up, down))
	hist := filepath.Join(e.dir, "h.jsonl")
	htmlOut := filepath.Join(e.dir, "status.html")
	jsonOut := filepath.Join(e.dir, "status.json")

	code := e.app.Run(context.Background(), []string{"run", "-c", path, "--history", hist, "--html", htmlOut, "--json", jsonOut, "--cycles", "3"})
	if code != ExitOK {
		t.Fatalf("run code = %d stderr=%s", code, e.stderr)
	}
	results, _, err := history.Load(hist, time.Time{})
	if err != nil || len(results) != 6 {
		t.Fatalf("expected 6 results (2 targets x 3 cycles), got %d err=%v", len(results), err)
	}
	if !strings.Contains(e.stdout.String(), "FAIL broken") {
		t.Errorf("stdout:\n%s", e.stdout)
	}
	html, _ := os.ReadFile(htmlOut)
	if !strings.Contains(string(html), "Outage detected") || !strings.Contains(string(html), "Test status") {
		t.Errorf("html page missing content")
	}
	js, _ := os.ReadFile(jsonOut)
	if !strings.Contains(string(js), `"checks": 3`) {
		t.Errorf("json page:\n%s", js)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	path := e.write(t, "c.yaml", cfg(up, down))
	ctx, cancel := context.WithCancel(context.Background())
	e.app.Sleep = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}
	code := e.app.Run(ctx, []string{"run", "-c", path, "--history", filepath.Join(e.dir, "h.jsonl"), "--quiet"})
	if code != ExitOK {
		t.Fatalf("code = %d", code)
	}
	if e.stdout.Len() != 0 {
		t.Errorf("--quiet should suppress output, got %q", e.stdout)
	}
}

func TestReportAndCompact(t *testing.T) {
	up, down := servers(t)
	e := newEnv(t)
	path := e.write(t, "c.yaml", cfg(up, down))
	hist := filepath.Join(e.dir, "h.jsonl")
	if code := e.app.Run(context.Background(), []string{"run", "-c", path, "--history", hist, "--cycles", "2", "--quiet"}); code != ExitOK {
		t.Fatalf("run code = %d", code)
	}

	e.stdout.Reset()
	if code := e.app.Run(context.Background(), []string{"report", "-c", path, "--history", hist, "--format", "markdown"}); code != ExitOK {
		t.Fatalf("report code = %d stderr=%s", code, e.stderr)
	}
	if !strings.Contains(e.stdout.String(), "## Test status") || !strings.Contains(e.stdout.String(), "🔴 down") {
		t.Errorf("markdown report:\n%s", e.stdout)
	}

	out := filepath.Join(e.dir, "page.html")
	if code := e.app.Run(context.Background(), []string{"report", "--history", hist, "--format", "html", "-o", out, "--window", "0"}); code != ExitOK {
		t.Fatalf("report -o code = %d", code)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("report file not written: %v", err)
	}

	e.clock = e.clock.Add(48 * time.Hour)
	e.stdout.Reset()
	if code := e.app.Run(context.Background(), []string{"compact", "--history", hist, "--keep", "24h"}); code != ExitOK {
		t.Fatalf("compact code = %d", code)
	}
	if !strings.Contains(e.stdout.String(), "removed 4 result(s)") {
		t.Errorf("compact output: %s", e.stdout)
	}
	if code := e.app.Run(context.Background(), []string{"compact", "--history", hist, "--keep", "0s"}); code != ExitUsage {
		t.Errorf("compact with zero keep should be a usage error, got %d", code)
	}
}

func TestReportWarnsOnMalformedHistory(t *testing.T) {
	e := newEnv(t)
	hist := e.write(t, "h.jsonl", "garbage\n")
	if code := e.app.Run(context.Background(), []string{"report", "--history", hist}); code != ExitOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "skipped 1 malformed") {
		t.Errorf("stderr = %q", e.stderr)
	}
}
