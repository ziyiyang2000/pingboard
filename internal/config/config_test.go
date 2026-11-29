package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `
title: Acme status
defaults:
  timeout: 3s
  interval: 30s
  headers:
    Accept: application/json
  expect:
    status: [200, 204]
targets:
  - name: api
    url: https://api.example.com/health
    tags: [prod, api]
  - name: web
    url: https://example.com
    method: head
    interval: 1m
    headers:
      Accept: text/html
    expect:
      status: [200]
      body_contains: Welcome
      max_latency: 750ms
`

func TestParseAppliesDefaults(t *testing.T) {
	cfg, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Title != "Acme status" {
		t.Errorf("title = %q", cfg.Title)
	}
	api := cfg.Targets[0]
	if api.Method != "GET" || api.Timeout.Duration != 3*time.Second || api.Interval.Duration != 30*time.Second {
		t.Errorf("api defaults not applied: %+v", api)
	}
	if len(api.Expect.Status) != 2 || api.Expect.Status[1] != 204 {
		t.Errorf("api expect status = %v", api.Expect.Status)
	}
	if api.Headers["Accept"] != "application/json" {
		t.Errorf("default header missing: %v", api.Headers)
	}
}

func TestParseTargetOverrides(t *testing.T) {
	cfg, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	web := cfg.Targets[1]
	if web.Method != "HEAD" {
		t.Errorf("method should be upper-cased, got %q", web.Method)
	}
	if web.Interval.Duration != time.Minute {
		t.Errorf("interval = %s", web.Interval)
	}
	if web.Headers["Accept"] != "text/html" {
		t.Errorf("target header should win: %v", web.Headers)
	}
	if web.Expect.MaxLatency.Duration != 750*time.Millisecond || web.Expect.BodyContains != "Welcome" {
		t.Errorf("expect = %+v", web.Expect)
	}
}

func TestParseBuiltInDefaults(t *testing.T) {
	cfg, err := Parse([]byte("targets:\n  - name: a\n    url: http://localhost:8080\n"))
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Targets[0]
	if cfg.Title != DefaultTitle || a.Timeout.Duration != DefaultTimeout || a.Interval.Duration != DefaultInterval {
		t.Errorf("built-in defaults not applied: %+v", a)
	}
	if len(a.Expect.Status) != 1 || a.Expect.Status[0] != 200 {
		t.Errorf("default expected status = %v", a.Expect.Status)
	}
}

func TestDurationFormats(t *testing.T) {
	cases := map[string]time.Duration{"250ms": 250 * time.Millisecond, "2m": 2 * time.Minute, "15": 15 * time.Second}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			doc := "targets:\n  - name: a\n    url: http://x.test\n    interval: 10m\n    timeout: " + in + "\n"
			cfg, err := Parse([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Targets[0].Timeout.Duration; got != want {
				t.Errorf("got %s want %s", got, want)
			}
		})
	}
}

func TestDurationInvalid(t *testing.T) {
	_, err := Parse([]byte("targets:\n  - name: a\n    url: http://x.test\n    timeout: soon\n"))
	if err == nil || !strings.Contains(err.Error(), "invalid duration") {
		t.Fatalf("expected invalid duration error, got %v", err)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := []struct {
		name, doc, want string
	}{
		{"empty", "", "config is empty"},
		{"no targets", "title: x\n", "no targets defined"},
		{"missing name", "targets:\n  - url: http://x.test\n", "name is required"},
		{"missing url", "targets:\n  - name: a\n", "url is required"},
		{"relative url", "targets:\n  - name: a\n    url: /health\n", "absolute http(s) URL"},
		{"ftp url", "targets:\n  - name: a\n    url: ftp://x.test\n", "absolute http(s) URL"},
		{"bad method", "targets:\n  - name: a\n    url: http://x.test\n    method: FETCH\n", "unsupported method"},
		{"duplicate", "targets:\n  - name: a\n    url: http://x.test\n  - name: a\n    url: http://y.test\n", "duplicate name"},
		{"timeout > interval", "targets:\n  - name: a\n    url: http://x.test\n    timeout: 20s\n    interval: 10s\n", "must not exceed interval"},
		{"interval too small", "targets:\n  - name: a\n    url: http://x.test\n    timeout: 100ms\n    interval: 500ms\n", "at least 1s"},
		{"bad status", "targets:\n  - name: a\n    url: http://x.test\n    expect:\n      status: [42]\n", "invalid expected status 42"},
		{"unknown field", "targets:\n  - name: a\n    url: http://x.test\n    retries: 3\n", "field retries not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestValidationReportsAllProblems(t *testing.T) {
	_, err := Parse([]byte("targets:\n  - name: a\n  - url: nope\n"))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"url is required", "name is required", "absolute http(s) URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestFilterByTag(t *testing.T) {
	cfg, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Filter(""); len(got) != 2 {
		t.Errorf("empty tag should return all, got %d", len(got))
	}
	got := cfg.Filter("PROD")
	if len(got) != 1 || got[0].Name != "api" {
		t.Errorf("Filter(PROD) = %v", got)
	}
	if got := cfg.Filter("missing"); len(got) != 0 {
		t.Errorf("Filter(missing) = %v", got)
	}
}

func TestLoadFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pingboard.yaml")
	if err := os.WriteFile(path, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) != 2 {
		t.Errorf("targets = %d", len(cfg.Targets))
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("expected error for missing file")
	}
}
