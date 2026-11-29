package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/stats"
)

var now = time.Date(2026, 5, 1, 9, 30, 0, 0, time.UTC)

func page() Page {
	return NewPage("Acme <status>", now, "24h", []stats.Summary{
		{Target: "api", URL: "https://api.test", Status: stats.StatusUp, Checks: 10, UptimePercent: 100, P50: 42 * time.Millisecond, P95: 120 * time.Millisecond, P99: 130 * time.Millisecond, LastChecked: now.Add(-30 * time.Second), LastStatusCode: 200, Recent: []bool{true, true}},
		{Target: "db|proxy", Status: stats.StatusDown, Checks: 4, Failures: 2, UptimePercent: 50, LastError: "timeout", Recent: []bool{true, false}},
		{Target: "idle", Status: stats.StatusUnknown},
	})
}

func TestMs(t *testing.T) {
	cases := map[time.Duration]string{0: "-", 1500 * time.Microsecond: "1.5ms", 42 * time.Millisecond: "42ms", 1234 * time.Millisecond: "1234ms"}
	for in, want := range cases {
		if got := Ms(in); got != want {
			t.Errorf("Ms(%s) = %q want %q", in, got, want)
		}
	}
}

func TestSparkline(t *testing.T) {
	if got := Sparkline([]bool{true, false, true}); got != "▮▯▮" {
		t.Errorf("Sparkline = %q", got)
	}
}

func TestNewPageOverall(t *testing.T) {
	if p := page(); p.Overall != stats.StatusDown {
		t.Errorf("overall = %s", p.Overall)
	}
}

func TestTable(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, FormatTable, page()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"TARGET", "api", "UP", "100.00%", "42ms", "DOWN", "timeout", "Overall: DOWN"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

func TestJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, FormatJSON, page()); err != nil {
		t.Fatal(err)
	}
	var decoded Page
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if decoded.Overall != stats.StatusDown || len(decoded.Targets) != 3 || decoded.Targets[0].P50 != 42*time.Millisecond {
		t.Errorf("decoded = %+v", decoded)
	}
}

func TestMarkdownEscapesPipes(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, "md", page()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `db\|proxy`) || !strings.Contains(out, "🔴 down") || !strings.Contains(out, "| Target |") {
		t.Errorf("markdown output:\n%s", out)
	}
}

func TestHTMLEscapesAndRendersStatus(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, FormatHTML, page()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "<status>") {
		t.Error("title must be HTML-escaped")
	}
	for _, want := range []string{"Acme &lt;status&gt;", "Outage detected", `class="pill down"`, "30s ago", `class="bar fail"`, "never"} {
		if !strings.Contains(out, want) {
			t.Errorf("html missing %q", want)
		}
	}
}

func TestHTMLAllOperational(t *testing.T) {
	p := NewPage("ok", now, "", []stats.Summary{{Target: "a", Status: stats.StatusUp, Checks: 1, UptimePercent: 100}})
	var buf bytes.Buffer
	if err := HTML(&buf, p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "All systems operational") {
		t.Error("expected operational banner")
	}
}

func TestRenderUnknownFormat(t *testing.T) {
	if err := Render(&bytes.Buffer{}, "xml", page()); err == nil || !strings.Contains(err.Error(), "unknown format") {
		t.Fatalf("expected unknown format error, got %v", err)
	}
}
