package probe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ziyiyang2000/pingboard/internal/config"
)

func target(url string) config.Target {
	return config.Target{
		Name:    "t",
		URL:     url,
		Method:  "GET",
		Timeout: config.Duration{Duration: 2 * time.Second},
		Expect:  config.Expect{Status: []int{200}},
	}
}

func TestCheckSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.UserAgent(), "pingboard/") {
			t.Errorf("user agent = %q", r.UserAgent())
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	res := New("test").Check(context.Background(), target(srv.URL))
	if !res.OK || res.StatusCode != 200 || res.Error != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Latency <= 0 {
		t.Errorf("latency should be positive, got %s", res.Latency)
	}
}

func TestCheckUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	res := New("test").Check(context.Background(), target(srv.URL))
	if res.OK || res.StatusCode != 503 || !strings.Contains(res.Error, "unexpected status 503") {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestCheckBodyContains(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"status":"healthy"}`)
	}))
	defer srv.Close()

	tg := target(srv.URL)
	tg.Expect.BodyContains = `"healthy"`
	if res := New("test").Check(context.Background(), tg); !res.OK {
		t.Fatalf("expected OK, got %+v", res)
	}
	tg.Expect.BodyContains = "degraded"
	res := New("test").Check(context.Background(), tg)
	if res.OK || !strings.Contains(res.Error, "body does not contain") {
		t.Fatalf("expected body failure, got %+v", res)
	}
}

func TestCheckTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	tg := target(srv.URL)
	tg.Timeout.Duration = 50 * time.Millisecond
	res := New("test").Check(context.Background(), tg)
	if res.OK || res.Error != "timeout" {
		t.Fatalf("expected timeout, got %+v", res)
	}
}

func TestCheckConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	res := New("test").Check(context.Background(), target(url))
	if res.OK || res.Error != "connection refused" {
		t.Fatalf("expected connection refused, got %+v", res)
	}
}

func TestCheckDoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	tg := target(srv.URL)
	tg.Expect.Status = []int{301, 302}
	res := New("test").Check(context.Background(), tg)
	if !res.OK || res.StatusCode != 302 {
		t.Fatalf("expected 302 to satisfy expectation, got %+v", res)
	}
}

func TestCheckSendsMethodHeadersAndBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer x" || string(body) != `{"ping":1}` {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	tg := target(srv.URL)
	tg.Method = "POST"
	tg.Body = `{"ping":1}`
	tg.Headers = map[string]string{"Authorization": "Bearer x"}
	tg.Expect.Status = []int{202}
	if res := New("test").Check(context.Background(), tg); !res.OK {
		t.Fatalf("expected OK, got %+v", res)
	}
}

func TestCheckMarksSlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(30 * time.Millisecond)
	}))
	defer srv.Close()

	tg := target(srv.URL)
	tg.Expect.MaxLatency.Duration = 5 * time.Millisecond
	res := New("test").Check(context.Background(), tg)
	if !res.OK || !res.Slow {
		t.Fatalf("expected OK but slow, got %+v", res)
	}
}

func TestEvaluate(t *testing.T) {
	e := config.Expect{Status: []int{200, 201}, BodyContains: "pong"}
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{200, "pong", ""},
		{201, "xx pong xx", ""},
		{404, "pong", "unexpected status 404 (want 200,201)"},
		{200, "ping", `body does not contain "pong"`},
	}
	for _, c := range cases {
		if got := Evaluate(e, c.status, []byte(c.body)); got != c.want {
			t.Errorf("Evaluate(%d,%q) = %q want %q", c.status, c.body, got, c.want)
		}
	}
}

func TestEvaluateNoExpectations(t *testing.T) {
	if got := Evaluate(config.Expect{}, 500, nil); got != "" {
		t.Errorf("empty expectations should pass, got %q", got)
	}
}
