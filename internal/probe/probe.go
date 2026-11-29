// Package probe performs a single HTTP check against a target and evaluates
// the configured expectations.
package probe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/config"
)

// maxBodyBytes caps how much of a response body is read for assertions.
const maxBodyBytes = 1 << 20

// Result is the outcome of a single probe.
type Result struct {
	Target     string        `json:"target"`
	URL        string        `json:"url"`
	Time       time.Time     `json:"time"`
	StatusCode int           `json:"status_code,omitempty"`
	Latency    time.Duration `json:"latency_ns"`
	OK         bool          `json:"ok"`
	Slow       bool          `json:"slow,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// Prober executes HTTP checks. The zero value is not usable; use New.
type Prober struct {
	Client    *http.Client
	UserAgent string
	Now       func() time.Time
}

// New returns a Prober that does not follow redirects automatically, so that
// 3xx responses can be asserted on explicitly.
func New(version string) *Prober {
	return &Prober{
		Client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		UserAgent: "pingboard/" + version,
		Now:       time.Now,
	}
}

// Check runs one probe against t. It never returns an error: failures are
// recorded on the Result so they can be reported and stored.
func (p *Prober) Check(ctx context.Context, t config.Target) Result {
	res := Result{Target: t.Name, URL: t.URL, Time: p.Now().UTC()}

	ctx, cancel := context.WithTimeout(ctx, t.Timeout.Duration)
	defer cancel()

	var body io.Reader
	if t.Body != "" {
		body = strings.NewReader(t.Body)
	}
	req, err := http.NewRequestWithContext(ctx, t.Method, t.URL, body)
	if err != nil {
		res.Error = fmt.Sprintf("build request: %v", err)
		return res
	}
	req.Header.Set("User-Agent", p.UserAgent)
	for k, v := range t.Headers {
		req.Header.Set(k, v)
	}

	start := p.Now()
	resp, err := p.Client.Do(req)
	if err != nil {
		res.Latency = p.Now().Sub(start)
		res.Error = classify(err)
		return res
	}
	defer resp.Body.Close()

	var content []byte
	if t.Expect.BodyContains != "" {
		content, err = io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	} else {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	}
	res.Latency = p.Now().Sub(start)
	res.StatusCode = resp.StatusCode
	if err != nil {
		res.Error = "read body: " + classify(err)
		return res
	}

	res.Error = Evaluate(t.Expect, resp.StatusCode, content)
	res.OK = res.Error == ""
	if t.Expect.MaxLatency.Duration > 0 && res.Latency > t.Expect.MaxLatency.Duration {
		res.Slow = true
	}
	return res
}

// Evaluate applies expectations to a response and returns a human-readable
// failure reason, or "" when every expectation holds.
func Evaluate(e config.Expect, status int, body []byte) string {
	if len(e.Status) > 0 && !slices.Contains(e.Status, status) {
		return fmt.Sprintf("unexpected status %d (want %s)", status, joinInts(e.Status))
	}
	if e.BodyContains != "" && !strings.Contains(string(body), e.BodyContains) {
		return fmt.Sprintf("body does not contain %q", e.BodyContains)
	}
	return ""
}

func classify(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "actively refused"):
		return "connection refused"
	case strings.Contains(msg, "no such host"):
		return "dns lookup failed"
	case strings.Contains(msg, "Client.Timeout"), strings.Contains(msg, "deadline exceeded"):
		return "timeout"
	case strings.Contains(msg, "certificate"):
		return "tls: " + msg
	}
	return msg
}

func joinInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = fmt.Sprint(x)
	}
	return strings.Join(parts, ",")
}
