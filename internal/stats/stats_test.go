package stats

import (
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/probe"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func res(target string, i int, ok bool, ms int) probe.Result {
	r := probe.Result{Target: target, URL: "https://" + target + ".test", Time: t0.Add(time.Duration(i) * time.Minute), OK: ok, Latency: time.Duration(ms) * time.Millisecond, StatusCode: 200}
	if !ok {
		r.StatusCode = 500
		r.Error = "unexpected status 500"
	}
	return r
}

func TestPercentile(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	cases := map[float64]time.Duration{0: 1 * time.Millisecond, 50: 50 * time.Millisecond, 95: 95 * time.Millisecond, 99: 99 * time.Millisecond, 100: 100 * time.Millisecond}
	for p, want := range cases {
		if got := Percentile(d, p); got != want {
			t.Errorf("p%.0f = %s want %s", p, got, want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("empty slice should return 0")
	}
	if got := Percentile([]time.Duration{7}, 99); got != 7 {
		t.Errorf("single element p99 = %s", got)
	}
}

func TestSummarizeAllUp(t *testing.T) {
	var rs []probe.Result
	for i, ms := range []int{10, 20, 30, 40} {
		rs = append(rs, res("api", i, true, ms))
	}
	s := Summarize(rs, []string{"api"})[0]
	if s.Status != StatusUp || s.Checks != 4 || s.Failures != 0 || s.UptimePercent != 100 {
		t.Fatalf("unexpected summary %+v", s)
	}
	if s.Min != 10*time.Millisecond || s.Max != 40*time.Millisecond || s.Mean != 25*time.Millisecond || s.P50 != 20*time.Millisecond {
		t.Errorf("latency stats wrong: %+v", s)
	}
	if s.URL != "https://api.test" || s.LastStatusCode != 200 {
		t.Errorf("last fields wrong: %+v", s)
	}
}

func TestSummarizeDownWhenLastFails(t *testing.T) {
	rs := []probe.Result{res("api", 0, true, 10), res("api", 1, false, 0), res("api", 2, false, 0)}
	s := Summarize(rs, nil)[0]
	if s.Status != StatusDown || s.ConsecFails != 2 || s.LastError == "" {
		t.Fatalf("unexpected summary %+v", s)
	}
	if s.UptimePercent != 33.33 {
		t.Errorf("uptime = %v", s.UptimePercent)
	}
}

func TestSummarizeDegradedAfterRecentFailure(t *testing.T) {
	rs := []probe.Result{res("api", 0, false, 0), res("api", 1, true, 10)}
	if s := Summarize(rs, nil)[0]; s.Status != StatusDegraded {
		t.Fatalf("status = %s", s.Status)
	}
}

func TestSummarizeRecoveredAfterWindow(t *testing.T) {
	rs := []probe.Result{res("api", 0, false, 0)}
	for i := 1; i <= RecentWindow; i++ {
		rs = append(rs, res("api", i, true, 10))
	}
	s := Summarize(rs, nil)[0]
	if s.Status != StatusUp || len(s.Recent) != RecentWindow {
		t.Fatalf("expected up with %d recent, got %+v", RecentWindow, s)
	}
}

func TestSummarizeDegradedWhenSlow(t *testing.T) {
	r := res("api", 0, true, 900)
	r.Slow = true
	if s := Summarize([]probe.Result{r}, nil)[0]; s.Status != StatusDegraded {
		t.Fatalf("status = %s", s.Status)
	}
}

func TestSummarizeSortsByTime(t *testing.T) {
	rs := []probe.Result{res("api", 2, true, 10), res("api", 0, true, 10), res("api", 1, false, 0)}
	s := Summarize(rs, nil)[0]
	if !s.LastChecked.Equal(t0.Add(2*time.Minute)) || s.ConsecFails != 0 {
		t.Fatalf("results not sorted: %+v", s)
	}
}

func TestSummarizeOrderingAndUnknown(t *testing.T) {
	rs := []probe.Result{res("zeta", 0, true, 1), res("alpha", 0, true, 1), res("api", 0, true, 1)}
	sums := Summarize(rs, []string{"api", "idle"})
	got := []string{}
	for _, s := range sums {
		got = append(got, s.Target)
	}
	want := []string{"api", "idle", "alpha", "zeta"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v want %v", got, want)
		}
	}
	if sums[1].Status != StatusUnknown {
		t.Errorf("target without results should be unknown, got %s", sums[1].Status)
	}
}

func TestOverall(t *testing.T) {
	mk := func(ss ...Status) []Summary {
		var out []Summary
		for _, s := range ss {
			out = append(out, Summary{Status: s})
		}
		return out
	}
	cases := []struct {
		in   []Summary
		want Status
	}{
		{mk(), StatusUnknown},
		{mk(StatusUnknown, StatusUp), StatusUp},
		{mk(StatusUp, StatusDegraded), StatusDegraded},
		{mk(StatusDegraded, StatusDown, StatusUp), StatusDown},
	}
	for _, c := range cases {
		if got := Overall(c.in); got != c.want {
			t.Errorf("Overall = %s want %s", got, c.want)
		}
	}
}
