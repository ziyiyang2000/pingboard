// Package config loads and validates pingboard YAML configuration files.
package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration wraps time.Duration so it can be written as "5s" or "250ms" in YAML.
type Duration struct {
	time.Duration
}

// UnmarshalYAML accepts Go duration strings ("1m30s") or integer seconds.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return fmt.Errorf("invalid duration %q", node.Value)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		d.Duration = 0
		return nil
	}
	if parsed, err := time.ParseDuration(s); err == nil {
		d.Duration = parsed
		return nil
	}
	var secs int
	if _, err := fmt.Sscanf(s, "%d", &secs); err == nil && fmt.Sprint(secs) == s {
		d.Duration = time.Duration(secs) * time.Second
		return nil
	}
	return fmt.Errorf("invalid duration %q (use values like 500ms, 5s, 1m)", s)
}

// MarshalYAML writes the duration back in Go string form.
func (d Duration) MarshalYAML() (any, error) {
	return d.String(), nil
}

// Expect describes the assertions applied to a probe response.
type Expect struct {
	Status       []int    `yaml:"status"`
	BodyContains string   `yaml:"body_contains"`
	MaxLatency   Duration `yaml:"max_latency"`
}

// Target is a single HTTP endpoint to monitor.
type Target struct {
	Name     string            `yaml:"name"`
	URL      string            `yaml:"url"`
	Method   string            `yaml:"method"`
	Headers  map[string]string `yaml:"headers"`
	Body     string            `yaml:"body"`
	Timeout  Duration          `yaml:"timeout"`
	Interval Duration          `yaml:"interval"`
	Expect   Expect            `yaml:"expect"`
	Tags     []string          `yaml:"tags"`
}

// HasTag reports whether the target carries the given tag (case-insensitive).
func (t Target) HasTag(tag string) bool {
	for _, x := range t.Tags {
		if strings.EqualFold(x, tag) {
			return true
		}
	}
	return false
}

// Defaults are applied to every target that does not override a field.
type Defaults struct {
	Method   string            `yaml:"method"`
	Timeout  Duration          `yaml:"timeout"`
	Interval Duration          `yaml:"interval"`
	Headers  map[string]string `yaml:"headers"`
	Expect   Expect            `yaml:"expect"`
}

// Config is the top-level configuration document.
type Config struct {
	Title    string   `yaml:"title"`
	Defaults Defaults `yaml:"defaults"`
	Targets  []Target `yaml:"targets"`
}

// Built-in fallbacks used when neither the target nor defaults set a value.
const (
	DefaultMethod   = "GET"
	DefaultTimeout  = 10 * time.Second
	DefaultInterval = 60 * time.Second
	DefaultTitle    = "Service status"
)

// Load reads, parses, normalizes and validates a config file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return Parse(data)
}

// Parse parses YAML bytes, applies defaults and validates the result.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("config is empty")
		}
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Title == "" {
		c.Title = DefaultTitle
	}
	d := c.Defaults
	if d.Method == "" {
		d.Method = DefaultMethod
	}
	if d.Timeout.Duration == 0 {
		d.Timeout.Duration = DefaultTimeout
	}
	if d.Interval.Duration == 0 {
		d.Interval.Duration = DefaultInterval
	}
	if len(d.Expect.Status) == 0 {
		d.Expect.Status = []int{200}
	}
	c.Defaults = d
	for i := range c.Targets {
		t := &c.Targets[i]
		if t.Method == "" {
			t.Method = d.Method
		}
		t.Method = strings.ToUpper(t.Method)
		if t.Timeout.Duration == 0 {
			t.Timeout = d.Timeout
		}
		if t.Interval.Duration == 0 {
			t.Interval = d.Interval
		}
		if len(t.Expect.Status) == 0 {
			t.Expect.Status = append([]int(nil), d.Expect.Status...)
		}
		if t.Expect.BodyContains == "" {
			t.Expect.BodyContains = d.Expect.BodyContains
		}
		if t.Expect.MaxLatency.Duration == 0 {
			t.Expect.MaxLatency = d.Expect.MaxLatency
		}
		if len(d.Headers) > 0 {
			merged := make(map[string]string, len(d.Headers)+len(t.Headers))
			for k, v := range d.Headers {
				merged[k] = v
			}
			for k, v := range t.Headers {
				merged[k] = v
			}
			t.Headers = merged
		}
	}
}

var validMethods = map[string]bool{
	"GET": true, "HEAD": true, "POST": true, "PUT": true,
	"PATCH": true, "DELETE": true, "OPTIONS": true,
}

// Validate checks the configuration and returns all problems found, joined.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Targets) == 0 {
		errs = append(errs, errors.New("no targets defined"))
	}
	seen := map[string]bool{}
	for i, t := range c.Targets {
		label := fmt.Sprintf("targets[%d]", i)
		if t.Name == "" {
			errs = append(errs, fmt.Errorf("%s: name is required", label))
		} else {
			label = fmt.Sprintf("target %q", t.Name)
			if seen[t.Name] {
				errs = append(errs, fmt.Errorf("%s: duplicate name", label))
			}
			seen[t.Name] = true
		}
		u, err := url.Parse(t.URL)
		switch {
		case t.URL == "":
			errs = append(errs, fmt.Errorf("%s: url is required", label))
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			errs = append(errs, fmt.Errorf("%s: url must be an absolute http(s) URL, got %q", label, t.URL))
		}
		if !validMethods[t.Method] {
			errs = append(errs, fmt.Errorf("%s: unsupported method %q", label, t.Method))
		}
		if t.Timeout.Duration < 0 || t.Interval.Duration < 0 {
			errs = append(errs, fmt.Errorf("%s: durations must be positive", label))
		}
		if t.Interval.Duration > 0 && t.Interval.Duration < time.Second {
			errs = append(errs, fmt.Errorf("%s: interval must be at least 1s", label))
		}
		if t.Timeout.Duration > t.Interval.Duration {
			errs = append(errs, fmt.Errorf("%s: timeout (%s) must not exceed interval (%s)", label, t.Timeout, t.Interval))
		}
		for _, s := range t.Expect.Status {
			if s < 100 || s > 599 {
				errs = append(errs, fmt.Errorf("%s: invalid expected status %d", label, s))
			}
		}
	}
	return errors.Join(errs...)
}

// Filter returns the targets that carry tag; an empty tag returns all targets.
func (c *Config) Filter(tag string) []Target {
	if tag == "" {
		return c.Targets
	}
	var out []Target
	for _, t := range c.Targets {
		if t.HasTag(tag) {
			out = append(out, t)
		}
	}
	return out
}
