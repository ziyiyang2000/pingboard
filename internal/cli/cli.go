// Package cli implements the pingboard command-line interface.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/config"
	"github.com/ziyiyang2000/pingboard/internal/history"
	"github.com/ziyiyang2000/pingboard/internal/probe"
	"github.com/ziyiyang2000/pingboard/internal/report"
	"github.com/ziyiyang2000/pingboard/internal/runner"
	"github.com/ziyiyang2000/pingboard/internal/stats"
)

// Version is overridden at build time with -ldflags "-X ...cli.Version=v0.1.0".
// When installed with "go install ...@vX.Y.Z" it falls back to the module version.
var Version = "dev"

func init() {
	if Version != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	}
}

// Exit codes.
const (
	ExitOK      = 0
	ExitFailing = 1
	ExitUsage   = 2
)

const usage = `pingboard - HTTP uptime and latency monitor

Usage:
  pingboard check    -c config.yaml [--format table|json|markdown|html] [--tag T]
  pingboard run      -c config.yaml [--history FILE] [--html FILE] [--json FILE] [--cycles N]
  pingboard report   -c config.yaml --history FILE [--window 24h] [--format F] [-o FILE]
  pingboard validate -c config.yaml
  pingboard compact  --history FILE --keep 168h
  pingboard version

Run "pingboard <command> -h" for command flags.
`

// App holds injectable dependencies so the CLI can be tested end to end.
type App struct {
	Stdout  io.Writer
	Stderr  io.Writer
	Checker runner.Checker
	Now     func() time.Time
	Sleep   func(ctx context.Context, d time.Duration) error
}

// New returns an App wired to real stdout, network and clock.
func New() *App {
	return &App{
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Checker: probe.New(Version),
		Now:     time.Now,
		Sleep: func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		},
	}
}

// Run dispatches args (without the program name) and returns an exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.Stderr, usage)
		return ExitUsage
	}
	cmd, rest := args[0], args[1:]
	var err error
	code := ExitOK
	switch cmd {
	case "check":
		code, err = a.check(ctx, rest)
	case "run":
		code, err = a.run(ctx, rest)
	case "report":
		code, err = a.report(rest)
	case "validate":
		code, err = a.validate(rest)
	case "compact":
		code, err = a.compact(rest)
	case "version", "--version", "-v":
		fmt.Fprintf(a.Stdout, "pingboard %s\n", Version)
	case "help", "-h", "--help":
		fmt.Fprint(a.Stdout, usage)
	default:
		fmt.Fprintf(a.Stderr, "unknown command %q\n\n%s", cmd, usage)
		return ExitUsage
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		var ue usageError
		if errors.As(err, &ue) {
			fmt.Fprintf(a.Stderr, "error: %v\n", err)
			return ExitUsage
		}
		fmt.Fprintf(a.Stderr, "error: %v\n", err)
		if code == ExitOK {
			code = ExitFailing
		}
	}
	return code
}

type usageError struct{ error }

func (a *App) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{err}
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
	}
	return nil
}

func loadConfig(path string) (*config.Config, error) {
	if path == "" {
		return nil, usageError{errors.New("-c/--config is required")}
	}
	return config.Load(path)
}

func names(ts []config.Target) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Name
	}
	return out
}

func (a *App) check(ctx context.Context, args []string) (int, error) {
	fs := a.flags("check")
	cfgPath := fs.String("c", "", "config file")
	fs.StringVar(cfgPath, "config", "", "config file")
	format := fs.String("format", report.FormatTable, "output format: "+strings.Join(report.Formats, ", "))
	tag := fs.String("tag", "", "only check targets with this tag")
	conc := fs.Int("concurrency", 8, "maximum parallel requests")
	if err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		return ExitUsage, err
	}
	targets := cfg.Filter(*tag)
	if len(targets) == 0 {
		return ExitUsage, usageError{fmt.Errorf("no targets match tag %q", *tag)}
	}
	results := runner.RunAll(ctx, a.Checker, targets, *conc)
	sums := stats.Summarize(results, names(targets))
	page := report.NewPage(cfg.Title, a.Now(), "", sums)
	if err := report.Render(a.Stdout, *format, page); err != nil {
		return ExitUsage, usageError{err}
	}
	if page.Overall == stats.StatusDown {
		return ExitFailing, nil
	}
	return ExitOK, nil
}

func (a *App) run(ctx context.Context, args []string) (int, error) {
	fs := a.flags("run")
	cfgPath := fs.String("c", "", "config file")
	fs.StringVar(cfgPath, "config", "", "config file")
	hist := fs.String("history", "pingboard-history.jsonl", "JSONL file results are appended to")
	htmlOut := fs.String("html", "", "write an HTML status page here after every cycle")
	jsonOut := fs.String("json", "", "write a JSON status document here after every cycle")
	window := fs.Duration("window", 24*time.Hour, "time window used for the exported pages")
	cycles := fs.Int("cycles", 0, "stop after N scheduling cycles (0 = run until interrupted)")
	tag := fs.String("tag", "", "only monitor targets with this tag")
	conc := fs.Int("concurrency", 8, "maximum parallel requests")
	quiet := fs.Bool("quiet", false, "do not print a line per check")
	if err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		return ExitUsage, err
	}
	targets := cfg.Filter(*tag)
	if len(targets) == 0 {
		return ExitUsage, usageError{fmt.Errorf("no targets match tag %q", *tag)}
	}
	sched := runner.NewScheduler(targets, a.Now())
	for n := 0; *cycles == 0 || n < *cycles; n++ {
		due := sched.Due(a.Now())
		if len(due) > 0 {
			results := runner.RunAll(ctx, a.Checker, due, *conc)
			if err := history.Append(*hist, results); err != nil {
				return ExitFailing, err
			}
			if !*quiet {
				for _, r := range results {
					fmt.Fprintln(a.Stdout, formatLine(r))
				}
			}
			if err := a.export(cfg, names(targets), *hist, *window, *htmlOut, *jsonOut); err != nil {
				return ExitFailing, err
			}
		}
		if *cycles != 0 && n == *cycles-1 {
			break
		}
		wait := sched.NextWake().Sub(a.Now())
		if wait < 0 {
			wait = 0
		}
		if err := a.Sleep(ctx, wait); err != nil {
			return ExitOK, nil // interrupted: clean shutdown
		}
	}
	return ExitOK, nil
}

func formatLine(r probe.Result) string {
	state := "OK  "
	if !r.OK {
		state = "FAIL"
	} else if r.Slow {
		state = "SLOW"
	}
	detail := fmt.Sprintf("HTTP %d", r.StatusCode)
	if r.Error != "" {
		detail = r.Error
	}
	return fmt.Sprintf("%s %s %-20s %8s  %s", r.Time.Local().Format("15:04:05"), state, r.Target, report.Ms(r.Latency), detail)
}

func (a *App) export(cfg *config.Config, order []string, hist string, window time.Duration, htmlOut, jsonOut string) error {
	if htmlOut == "" && jsonOut == "" {
		return nil
	}
	now := a.Now()
	results, _, err := history.Load(hist, now.Add(-window))
	if err != nil {
		return err
	}
	page := report.NewPage(cfg.Title, now, window.String(), stats.Summarize(results, order))
	for path, format := range map[string]string{htmlOut: report.FormatHTML, jsonOut: report.FormatJSON} {
		if path == "" {
			continue
		}
		if err := writeFileAtomic(path, func(w io.Writer) error { return report.Render(w, format, page) }); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(path string, fn func(io.Writer) error) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".pingboard-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := fn(f); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func (a *App) report(args []string) (int, error) {
	fs := a.flags("report")
	cfgPath := fs.String("c", "", "config file (optional; sets title and target order)")
	fs.StringVar(cfgPath, "config", "", "config file")
	hist := fs.String("history", "pingboard-history.jsonl", "JSONL history file")
	window := fs.Duration("window", 24*time.Hour, "only include results newer than this (0 = all)")
	format := fs.String("format", report.FormatTable, "output format: "+strings.Join(report.Formats, ", "))
	out := fs.String("o", "", "write to this file instead of stdout")
	if err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	title := config.DefaultTitle
	var order []string
	if *cfgPath != "" {
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			return ExitUsage, err
		}
		title, order = cfg.Title, names(cfg.Targets)
	}
	now := a.Now()
	var since time.Time
	windowLabel := "all"
	if *window > 0 {
		since = now.Add(-*window)
		windowLabel = window.String()
	}
	results, skipped, err := history.Load(*hist, since)
	if err != nil {
		return ExitFailing, err
	}
	if skipped > 0 {
		fmt.Fprintf(a.Stderr, "warning: skipped %d malformed history line(s)\n", skipped)
	}
	page := report.NewPage(title, now, windowLabel, stats.Summarize(results, order))
	render := func(w io.Writer) error { return report.Render(w, *format, page) }
	if *out != "" {
		if err := writeFileAtomic(*out, render); err != nil {
			return ExitFailing, err
		}
		fmt.Fprintf(a.Stderr, "wrote %s\n", *out)
		return ExitOK, nil
	}
	if err := render(a.Stdout); err != nil {
		return ExitUsage, usageError{err}
	}
	return ExitOK, nil
}

func (a *App) validate(args []string) (int, error) {
	fs := a.flags("validate")
	cfgPath := fs.String("c", "", "config file")
	fs.StringVar(cfgPath, "config", "", "config file")
	if err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		return ExitFailing, err
	}
	fmt.Fprintf(a.Stdout, "config OK: %d target(s)\n", len(cfg.Targets))
	for _, t := range cfg.Targets {
		fmt.Fprintf(a.Stdout, "  - %-20s %-6s %s every %s (timeout %s)\n", t.Name, t.Method, t.URL, t.Interval, t.Timeout)
	}
	return ExitOK, nil
}

func (a *App) compact(args []string) (int, error) {
	fs := a.flags("compact")
	hist := fs.String("history", "pingboard-history.jsonl", "JSONL history file")
	keep := fs.Duration("keep", 7*24*time.Hour, "keep results newer than this")
	if err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	if *keep <= 0 {
		return ExitUsage, usageError{errors.New("--keep must be positive")}
	}
	removed, err := history.Compact(*hist, a.Now().Add(-*keep))
	if err != nil {
		return ExitFailing, err
	}
	fmt.Fprintf(a.Stdout, "removed %d result(s) older than %s\n", removed, *keep)
	return ExitOK, nil
}
