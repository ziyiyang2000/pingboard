// Package report renders summaries as a terminal table, JSON, Markdown, or a
// self-contained HTML status page.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/stats"
)

// Format names accepted by Render.
const (
	FormatTable    = "table"
	FormatJSON     = "json"
	FormatMarkdown = "markdown"
	FormatHTML     = "html"
)

// Formats lists every supported output format.
var Formats = []string{FormatTable, FormatJSON, FormatMarkdown, FormatHTML}

// Page is everything a renderer needs.
type Page struct {
	Title       string          `json:"title"`
	GeneratedAt time.Time       `json:"generated_at"`
	Window      string          `json:"window,omitempty"`
	Overall     stats.Status    `json:"overall"`
	Targets     []stats.Summary `json:"targets"`
}

// NewPage builds a Page and computes the overall status.
func NewPage(title string, now time.Time, window string, sums []stats.Summary) Page {
	return Page{Title: title, GeneratedAt: now.UTC(), Window: window, Overall: stats.Overall(sums), Targets: sums}
}

// Render writes p to w in the requested format.
func Render(w io.Writer, format string, p Page) error {
	switch format {
	case FormatTable, "":
		return Table(w, p)
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	case FormatMarkdown, "md":
		return Markdown(w, p)
	case FormatHTML:
		return HTML(w, p)
	}
	return fmt.Errorf("unknown format %q (want one of %s)", format, strings.Join(Formats, ", "))
}

// Ms formats a duration as milliseconds with sensible precision.
func Ms(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	ms := float64(d) / float64(time.Millisecond)
	if ms < 10 {
		return fmt.Sprintf("%.1fms", ms)
	}
	return fmt.Sprintf("%.0fms", ms)
}

// Sparkline renders recent pass/fail checks as a compact string.
func Sparkline(recent []bool) string {
	var b strings.Builder
	for _, ok := range recent {
		if ok {
			b.WriteString("▮")
		} else {
			b.WriteString("▯")
		}
	}
	return b.String()
}

func uptime(s stats.Summary) string {
	if s.Checks == 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f%%", s.UptimePercent)
}

func detail(s stats.Summary) string {
	if s.LastError != "" {
		return s.LastError
	}
	if s.LastStatusCode != 0 {
		return fmt.Sprintf("HTTP %d", s.LastStatusCode)
	}
	return ""
}

// Table renders an aligned plain-text table.
func Table(w io.Writer, p Page) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TARGET\tSTATUS\tUPTIME\tCHECKS\tP50\tP95\tP99\tRECENT\tDETAIL")
	for _, s := range p.Targets {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n",
			s.Target, strings.ToUpper(string(s.Status)), uptime(s), s.Checks,
			Ms(s.P50), Ms(s.P95), Ms(s.P99), Sparkline(s.Recent), detail(s))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\nOverall: %s\n", strings.ToUpper(string(p.Overall)))
	return err
}

// Markdown renders a GitHub-flavoured Markdown table, handy for issues,
// pull-request comments or a STATUS.md file committed by CI.
func Markdown(w io.Writer, p Page) error {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", p.Title)
	fmt.Fprintf(&b, "Overall: **%s** · generated %s", strings.ToUpper(string(p.Overall)), p.GeneratedAt.Format(time.RFC3339))
	if p.Window != "" {
		fmt.Fprintf(&b, " · window %s", p.Window)
	}
	b.WriteString("\n\n| Target | Status | Uptime | p50 | p95 | Last result |\n|---|---|---|---|---|---|\n")
	for _, s := range p.Targets {
		fmt.Fprintf(&b, "| %s | %s %s | %s | %s | %s | %s |\n",
			mdEscape(s.Target), emoji(s.Status), s.Status, uptime(s), Ms(s.P50), Ms(s.P95), mdEscape(detail(s)))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func emoji(s stats.Status) string {
	switch s {
	case stats.StatusUp:
		return "🟢"
	case stats.StatusDegraded:
		return "🟡"
	case stats.StatusDown:
		return "🔴"
	}
	return "⚪"
}

func mdEscape(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}
