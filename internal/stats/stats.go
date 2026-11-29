// Package stats aggregates probe results into per-target summaries:
// uptime, latency percentiles and a current status.
package stats

import (
	"math"
	"sort"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/probe"
)

// Status is the derived health of a target.
type Status string

// Possible statuses, ordered from best to worst.
const (
	StatusUp       Status = "up"
	StatusDegraded Status = "degraded"
	StatusDown     Status = "down"
	StatusUnknown  Status = "unknown"
)

// RecentWindow is how many of the latest checks are considered when deciding
// whether a target that is currently passing should be marked degraded.
const RecentWindow = 5

// Summary describes one target over the analysed period.
type Summary struct {
	Target         string        `json:"target"`
	URL            string        `json:"url"`
	Status         Status        `json:"status"`
	Checks         int           `json:"checks"`
	Failures       int           `json:"failures"`
	UptimePercent  float64       `json:"uptime_percent"`
	Min            time.Duration `json:"min_ns"`
	Max            time.Duration `json:"max_ns"`
	Mean           time.Duration `json:"mean_ns"`
	P50            time.Duration `json:"p50_ns"`
	P95            time.Duration `json:"p95_ns"`
	P99            time.Duration `json:"p99_ns"`
	LastChecked    time.Time     `json:"last_checked"`
	LastStatusCode int           `json:"last_status_code,omitempty"`
	LastError      string        `json:"last_error,omitempty"`
	ConsecFails    int           `json:"consecutive_failures"`
	Recent         []bool        `json:"recent"`
}

// Percentile returns the p-th percentile (0-100) of sorted durations using
// the nearest-rank method. It returns 0 for an empty slice.
func Percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	return sorted[rank-1]
}

// Summarize groups results by target and computes a Summary for each. The
// order of the returned slice follows order (typically config order); targets
// present in results but absent from order are appended alphabetically.
// Targets in order with no results get StatusUnknown.
func Summarize(results []probe.Result, order []string) []Summary {
	byTarget := map[string][]probe.Result{}
	for _, r := range results {
		byTarget[r.Target] = append(byTarget[r.Target], r)
	}
	names := append([]string(nil), order...)
	known := map[string]bool{}
	for _, n := range order {
		known[n] = true
	}
	var extra []string
	for n := range byTarget {
		if !known[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	names = append(names, extra...)

	out := make([]Summary, 0, len(names))
	for _, n := range names {
		out = append(out, summarizeOne(n, byTarget[n]))
	}
	return out
}

func summarizeOne(name string, rs []probe.Result) Summary {
	s := Summary{Target: name, Status: StatusUnknown}
	if len(rs) == 0 {
		return s
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Time.Before(rs[j].Time) })

	var lat []time.Duration
	var total time.Duration
	for _, r := range rs {
		s.Checks++
		if !r.OK {
			s.Failures++
			continue
		}
		lat = append(lat, r.Latency)
		total += r.Latency
	}
	s.UptimePercent = math.Round(float64(s.Checks-s.Failures)/float64(s.Checks)*10000) / 100

	if len(lat) > 0 {
		sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
		s.Min, s.Max = lat[0], lat[len(lat)-1]
		s.Mean = total / time.Duration(len(lat))
		s.P50 = Percentile(lat, 50)
		s.P95 = Percentile(lat, 95)
		s.P99 = Percentile(lat, 99)
	}

	last := rs[len(rs)-1]
	s.URL = last.URL
	s.LastChecked = last.Time
	s.LastStatusCode = last.StatusCode
	s.LastError = last.Error
	for i := len(rs) - 1; i >= 0 && !rs[i].OK; i-- {
		s.ConsecFails++
	}

	start := len(rs) - RecentWindow
	if start < 0 {
		start = 0
	}
	recentSlow := false
	for _, r := range rs[start:] {
		s.Recent = append(s.Recent, r.OK)
		if r.Slow {
			recentSlow = true
		}
	}
	s.Status = derive(last, s.Recent, recentSlow)
	return s
}

func derive(last probe.Result, recent []bool, recentSlow bool) Status {
	if !last.OK {
		return StatusDown
	}
	if last.Slow || recentSlow {
		return StatusDegraded
	}
	for _, ok := range recent {
		if !ok {
			return StatusDegraded
		}
	}
	return StatusUp
}

// Overall returns the worst status across summaries, ignoring unknowns unless
// every target is unknown.
func Overall(sums []Summary) Status {
	worst := StatusUnknown
	rank := map[Status]int{StatusUnknown: 0, StatusUp: 1, StatusDegraded: 2, StatusDown: 3}
	for _, s := range sums {
		if rank[s.Status] > rank[worst] {
			worst = s.Status
		}
	}
	return worst
}
