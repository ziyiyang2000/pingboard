package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/config"
	"github.com/ziyiyang2000/pingboard/internal/probe"
)

type fakeChecker struct {
	inFlight, peak atomic.Int32
	delay          time.Duration
}

func (f *fakeChecker) Check(_ context.Context, t config.Target) probe.Result {
	n := f.inFlight.Add(1)
	for {
		p := f.peak.Load()
		if n <= p || f.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(f.delay)
	f.inFlight.Add(-1)
	return probe.Result{Target: t.Name, OK: true}
}

func targets(names ...string) []config.Target {
	var out []config.Target
	for _, n := range names {
		out = append(out, config.Target{Name: n, Interval: config.Duration{Duration: 10 * time.Second}})
	}
	return out
}

func TestRunAllPreservesOrder(t *testing.T) {
	res := RunAll(context.Background(), &fakeChecker{}, targets("a", "b", "c", "d"), 2)
	for i, want := range []string{"a", "b", "c", "d"} {
		if res[i].Target != want {
			t.Fatalf("res[%d] = %s want %s", i, res[i].Target, want)
		}
	}
}

func TestRunAllRespectsConcurrency(t *testing.T) {
	f := &fakeChecker{delay: 20 * time.Millisecond}
	RunAll(context.Background(), f, targets("a", "b", "c", "d", "e", "f"), 2)
	if p := f.peak.Load(); p > 2 || p < 1 {
		t.Fatalf("peak concurrency = %d, want <= 2", p)
	}
}

func TestRunAllZeroConcurrencyStillRuns(t *testing.T) {
	res := RunAll(context.Background(), &fakeChecker{}, targets("a", "b"), 0)
	if !res[0].OK || !res[1].OK {
		t.Fatalf("results: %+v", res)
	}
}

func TestRunAllCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeChecker{delay: 50 * time.Millisecond}
	res := RunAll(ctx, f, targets("a", "b", "c"), 1)
	canceled := 0
	for _, r := range res {
		if r.Error == "canceled" {
			canceled++
		}
	}
	if canceled == 0 {
		t.Fatal("expected at least one canceled result")
	}
}

func TestSchedulerDue(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ts := targets("fast", "slow")
	ts[1].Interval.Duration = 30 * time.Second
	s := NewScheduler(ts, start)

	if got := s.Due(start); len(got) != 2 {
		t.Fatalf("all targets should be due at start, got %d", len(got))
	}
	if got := s.Due(start.Add(5 * time.Second)); len(got) != 0 {
		t.Fatalf("nothing should be due at +5s, got %d", len(got))
	}
	if got := s.Due(start.Add(10 * time.Second)); len(got) != 1 || got[0].Name != "fast" {
		t.Fatalf("only fast should be due at +10s, got %v", got)
	}
	if got := s.Due(start.Add(30 * time.Second)); len(got) != 2 {
		t.Fatalf("both due at +30s, got %d", len(got))
	}
}

func TestSchedulerSkipsMissedSlots(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewScheduler(targets("a"), start)
	s.Due(start)
	if got := s.Due(start.Add(95 * time.Second)); len(got) != 1 {
		t.Fatalf("expected one run after a long pause, got %d", len(got))
	}
	if want := start.Add(100 * time.Second); !s.NextWake().Equal(want) {
		t.Fatalf("next wake = %v want %v", s.NextWake(), want)
	}
}
