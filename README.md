# pingboard

[![CI](https://github.com/ziyiyang2000/pingboard/actions/workflows/ci.yml/badge.svg)](https://github.com/ziyiyang2000/pingboard/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)

**A small, dependency-light HTTP uptime and latency monitor.** Describe your endpoints in one YAML file, run checks once (for CI or cron) or continuously, keep the results in a plain JSONL file, and publish a self-contained HTML status page, JSON document, or Markdown table.

[简体中文](README_zh.md)

<p align="center">
  <img src="docs/status-page.png" alt="pingboard HTML status page with two healthy targets and one failing target" width="760">
</p>

## Features

- **One YAML file** for all targets, with shared `defaults` (method, headers, timeout, interval, expectations) and per-target overrides. Unknown keys are rejected so typos do not pass silently.
- **Assertions**: allowed status codes, a required body substring, and a latency budget (`max_latency`) that marks a passing check as *slow*.
- **Bounded concurrency**: checks run in parallel with a configurable limit; results always come back in config order.
- **Per-target intervals**: the scheduler tracks each target independently and skips missed slots after a pause instead of firing a burst.
- **Status model**: `up`, `degraded` (passing now but failed or was slow within the last 5 checks), `down` (latest check failed), `unknown` (no data).
- **Statistics**: uptime %, min / mean / p50 / p95 / p99 latency (nearest-rank), consecutive failures, and a recent pass/fail strip.
- **Four output formats**: aligned terminal table, JSON, GitHub-flavoured Markdown, and a single-file HTML status page with dark mode and no external assets.
- **Plain-file storage**: results are appended to JSON Lines; `compact` prunes old entries via an atomic rewrite.
- **CI-friendly exit codes**: `check` exits `1` when any target is down and `2` on usage or config errors.
- Single static binary, one third-party dependency (`gopkg.in/yaml.v3`).

## Install

With Go 1.22+:

```bash
go install github.com/ziyiyang2000/pingboard/cmd/pingboard@latest
```

Or download a prebuilt binary for Linux, macOS or Windows from the [releases page](https://github.com/ziyiyang2000/pingboard/releases), or build from source:

```bash
git clone https://github.com/ziyiyang2000/pingboard.git
cd pingboard && make build
```

## Quick start

Create `pingboard.yaml` (a copy lives in [`examples/pingboard.yaml`](examples/pingboard.yaml)):

```yaml
title: Example status page

defaults:
  timeout: 5s
  interval: 30s
  expect:
    status: [200]

targets:
  - name: example-site
    url: https://example.com
    expect:
      body_contains: Example Domain
      max_latency: 1500ms
    tags: [web]

  - name: github-api
    url: https://api.github.com/zen
    headers:
      Accept: application/vnd.github+json
    tags: [api]

  - name: httpbin-503
    url: https://httpbin.org/status/503   # deliberately failing
    interval: 1m
    tags: [demo]
```

### Validate the config

```console
$ pingboard validate -c pingboard.yaml
config OK: 3 target(s)
  - example-site         GET    https://example.com every 30s (timeout 5s)
  - github-api           GET    https://api.github.com/zen every 30s (timeout 5s)
  - httpbin-503          GET    https://httpbin.org/status/503 every 1m0s (timeout 5s)
```

### One-shot check

```console
$ pingboard check -c pingboard.yaml
TARGET        STATUS  UPTIME   CHECKS  P50    P95    P99    RECENT  DETAIL
example-site  UP      100.00%  1       42ms   42ms   42ms   ▮       HTTP 200
github-api    UP      100.00%  1       109ms  109ms  109ms  ▮       HTTP 200
httpbin-503   DOWN    0.00%    1       -      -      -      ▯       unexpected status 503 (want 200)

Overall: DOWN
$ echo $?
1
```

Use `--tag api` to check a subset and `--format json|markdown|html` for machine-readable output.

### Continuous monitoring with a status page

```console
$ pingboard run -c pingboard.yaml --history history.jsonl --html status.html --cycles 3
22:38:24 OK   example-site             38ms  HTTP 200
22:38:24 OK   github-api               37ms  HTTP 200
22:38:24 FAIL httpbin-503              93ms  unexpected status 503 (want 200)
22:38:54 OK   example-site            8.7ms  HTTP 200
22:38:54 OK   github-api              5.6ms  HTTP 200
22:39:24 OK   example-site            8.0ms  HTTP 200
22:39:24 OK   github-api              7.3ms  HTTP 200
22:39:24 FAIL httpbin-503             6.3ms  unexpected status 503 (want 200)
```

Note how `httpbin-503` (interval `1m`) is only checked on every other cycle. Leave out `--cycles` to run until `Ctrl+C`; the status page is rewritten atomically after each cycle, so a web server can serve it directly.

### Reports from history

```console
$ pingboard report -c pingboard.yaml --history history.jsonl --format markdown
## Example status page

Overall: **DOWN** · generated 2026-11-29T14:39:24Z · window 24h0m0s

| Target | Status | Uptime | p50 | p95 | Last result |
|---|---|---|---|---|---|
| example-site | 🟢 up | 100.00% | 8.7ms | 38ms | HTTP 200 |
| github-api | 🟢 up | 100.00% | 7.3ms | 37ms | HTTP 200 |
| httpbin-503 | 🔴 down | 0.00% | - | - | unexpected status 503 (want 200) |
```

Write an HTML page with `--format html -o status.html`, and keep the history small with `pingboard compact --history history.jsonl --keep 168h`.

## Configuration reference

| Key | Where | Default | Description |
|-----|-------|---------|-------------|
| `title` | top level | `Service status` | Heading of reports and the status page |
| `name` | target | required | Unique identifier |
| `url` | target | required | Absolute `http://` or `https://` URL |
| `method` | target / defaults | `GET` | `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS` |
| `headers` | target / defaults | none | Merged; target values win |
| `body` | target | none | Request body |
| `timeout` | target / defaults | `10s` | Must not exceed `interval` |
| `interval` | target / defaults | `60s` | At least `1s` |
| `expect.status` | target / defaults | `[200]` | Allowed status codes. Redirects are **not** followed, so you can assert on `301`/`302` |
| `expect.body_contains` | target / defaults | none | Substring that must appear in the first 1 MiB of the body |
| `expect.max_latency` | target / defaults | none | Passing checks slower than this are marked slow (target becomes `degraded`) |
| `tags` | target | none | Used by `--tag` filters |

Durations accept Go syntax (`250ms`, `5s`, `1m30s`) or plain integer seconds.

## Architecture

```mermaid
flowchart LR
    Y[pingboard.yaml] --> C[config<br/>parse, defaults, validate]
    C --> S[runner.Scheduler<br/>per-target intervals]
    S -->|due targets| R[runner.RunAll<br/>bounded concurrency]
    R --> P[probe.Prober<br/>HTTP request + assertions]
    P -->|Result| H[(history<br/>JSONL file)]
    P -->|Result| ST[stats<br/>uptime, p50/p95/p99, status]
    H --> ST
    ST --> RP{report}
    RP --> T[terminal table]
    RP --> J[JSON]
    RP --> M[Markdown]
    RP --> W[HTML status page]
```

- `probe` never returns an error: network failures, timeouts and failed assertions are all recorded on the `Result`, so every outcome is stored and reported the same way.
- `runner.Checker` is an interface, which lets the CLI tests run complete `run`/`report`/`compact` flows against `httptest` servers with a fake clock and no real sleeping.
- Exports use write-to-temp-then-rename so readers never see a half-written page.

## Development

```bash
make test    # go test -race ./...
make lint    # gofmt, go vet, staticcheck
make dist    # cross-compile release binaries into dist/
```

The test suite has 57 test functions (72 including subtests) covering config validation, probe behaviour against local test servers (timeouts, refused connections, redirects, body assertions), scheduling, statistics, every renderer, and end-to-end CLI flows. CI runs lint on Linux and tests on Linux, macOS and Windows.

## Roadmap

- [ ] Notifications on state change (webhook, Slack, email)
- [ ] TCP, DNS and TLS-certificate-expiry checks
- [ ] Retries before marking a target down
- [ ] Daily uptime bars on the HTML page
- [ ] Optional Prometheus `/metrics` endpoint
- [ ] Docker image and GitHub Action wrapper

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
