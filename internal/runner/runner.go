// Package runner executes probes concurrently and schedules repeated checks.
package runner

import (
	"context"
	"sync"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/config"
	"github.com/ziyiyang2000/pingboard/internal/probe"
)

// Checker is the subset of probe.Prober the runner needs; it allows tests to
// substitute a fake.
type Checker interface {
	Check(ctx context.Context, t config.Target) probe.Result
}

// RunAll probes every target with at most concurrency requests in flight and
// returns results in the same order as targets.
func RunAll(ctx context.Context, c Checker, targets []config.Target, concurrency int) []probe.Result {
	if concurrency < 1 {
		concurrency = 1
	}
	results := make([]probe.Result, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t config.Target) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = probe.Result{Target: t.Name, URL: t.URL, Time: time.Now().UTC(), Error: "canceled"}
				return
			}
			defer func() { <-sem }()
			results[i] = c.Check(ctx, t)
		}(i, t)
	}
	wg.Wait()
	return results
}

// Scheduler tracks when each target is next due based on its interval.
type Scheduler struct {
	targets []config.Target
	next    map[string]time.Time
}

// NewScheduler makes every target due immediately at start.
func NewScheduler(targets []config.Target, start time.Time) *Scheduler {
	s := &Scheduler{targets: targets, next: make(map[string]time.Time, len(targets))}
	for _, t := range targets {
		s.next[t.Name] = start
	}
	return s
}

// Due returns the targets whose next run time is at or before now and
// advances their schedule by one interval (skipping missed slots).
func (s *Scheduler) Due(now time.Time) []config.Target {
	var due []config.Target
	for _, t := range s.targets {
		n := s.next[t.Name]
		if now.Before(n) {
			continue
		}
		due = append(due, t)
		iv := t.Interval.Duration
		for !n.After(now) {
			n = n.Add(iv)
		}
		s.next[t.Name] = n
	}
	return due
}

// NextWake returns the earliest upcoming due time across all targets.
func (s *Scheduler) NextWake() time.Time {
	var earliest time.Time
	for _, n := range s.next {
		if earliest.IsZero() || n.Before(earliest) {
			earliest = n
		}
	}
	return earliest
}
