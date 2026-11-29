package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/probe"
)

var t0 = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

func sample(n int) []probe.Result {
	var out []probe.Result
	for i := 0; i < n; i++ {
		out = append(out, probe.Result{Target: "api", Time: t0.Add(time.Duration(i) * time.Hour), OK: i%2 == 0, Latency: time.Duration(i) * time.Millisecond})
	}
	return out
}

func TestAppendAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, sample(3)); err != nil {
		t.Fatal(err)
	}
	if err := Append(path, sample(2)); err != nil {
		t.Fatal(err)
	}
	got, skipped, err := Load(path, time.Time{})
	if err != nil || skipped != 0 {
		t.Fatalf("Load err=%v skipped=%d", err, skipped)
	}
	if len(got) != 5 || got[1].Latency != time.Millisecond || got[1].OK {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestLoadMissingFile(t *testing.T) {
	got, _, err := Load(filepath.Join(t.TempDir(), "none.jsonl"), time.Time{})
	if err != nil || got != nil {
		t.Fatalf("expected empty result, got %v %v", got, err)
	}
}

func TestLoadSince(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, sample(10)); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path, t0.Add(7*time.Hour))
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d results, err %v", len(got), err)
	}
}

func TestReadSkipsMalformedLines(t *testing.T) {
	in := `{"target":"a","ok":true}
not json
{"ok":true}

{"target":"b","ok":false}
`
	got, skipped, err := Read(strings.NewReader(in), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || skipped != 2 {
		t.Fatalf("got %d results, %d skipped", len(got), skipped)
	}
}

func TestCompact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	if err := Append(path, sample(10)); err != nil {
		t.Fatal(err)
	}
	removed, err := Compact(path, t0.Add(4*time.Hour))
	if err != nil || removed != 4 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	got, _, _ := Load(path, time.Time{})
	if len(got) != 6 || !got[0].Time.Equal(t0.Add(4*time.Hour)) {
		t.Fatalf("after compact: %d results, first %v", len(got), got[0].Time)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Error("temp file should be gone")
	}
}
