// Package history persists probe results as append-only JSON Lines.
package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/probe"
)

// Append writes results to the JSONL file at path, creating it if needed.
func Append(path string, results []probe.Result) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open history: %w", err)
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, r := range results {
		if err := enc.Encode(r); err != nil {
			f.Close()
			return fmt.Errorf("write history: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return fmt.Errorf("write history: %w", err)
	}
	return f.Close()
}

// Load reads every result in path whose time is at or after since. A zero
// since returns everything. A missing file yields an empty slice. Malformed
// lines are skipped and counted in the returned skipped value.
func Load(path string, since time.Time) (results []probe.Result, skipped int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open history: %w", err)
	}
	defer f.Close()
	return Read(f, since)
}

// Read decodes JSONL results from r.
func Read(r io.Reader, since time.Time) ([]probe.Result, int, error) {
	var out []probe.Result
	skipped := 0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var res probe.Result
		if err := json.Unmarshal(line, &res); err != nil || res.Target == "" {
			skipped++
			continue
		}
		if !since.IsZero() && res.Time.Before(since) {
			continue
		}
		out = append(out, res)
	}
	if err := sc.Err(); err != nil {
		return out, skipped, fmt.Errorf("read history: %w", err)
	}
	return out, skipped, nil
}

// Compact rewrites path keeping only results at or after cutoff, and returns
// how many entries were removed. The rewrite goes through a temp file and an
// atomic rename so a crash never leaves a truncated history.
func Compact(path string, cutoff time.Time) (int, error) {
	all, _, err := Load(path, time.Time{})
	if err != nil {
		return 0, err
	}
	var keep []probe.Result
	for _, r := range all {
		if !r.Time.Before(cutoff) {
			keep = append(keep, r)
		}
	}
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err := Append(tmp, keep); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return 0, fmt.Errorf("replace history: %w", err)
	}
	return len(all) - len(keep), nil
}
