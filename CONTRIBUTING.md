# Contributing to pingboard

Thanks for taking the time to contribute! Bug reports, feature ideas and pull requests are all welcome.

## Development setup

You need Go 1.22 or newer.

```bash
git clone https://github.com/ziyiyang2000/pingboard.git
cd pingboard
make build      # builds ./pingboard
make test       # go test -race ./...
make lint       # gofmt, go vet, staticcheck
```

Install staticcheck with `go install honnef.co/go/tools/cmd/staticcheck@latest`.

## Project layout

| Path | Responsibility |
|------|----------------|
| `cmd/pingboard` | `main` package: signal handling only |
| `internal/cli` | Sub-commands, flag parsing, exit codes |
| `internal/config` | YAML loading, defaults, validation |
| `internal/probe` | One HTTP check and its assertions |
| `internal/runner` | Bounded-concurrency execution and per-target scheduling |
| `internal/history` | Append-only JSONL storage and compaction |
| `internal/stats` | Uptime, percentiles and status derivation |
| `internal/report` | Table, JSON, Markdown and HTML renderers |

## Pull requests

1. Open an issue first for larger changes so we can agree on the approach.
2. Keep changes focused and add tests for new behaviour. Tests should not hit the public internet; use `httptest`.
3. Run `make lint test` before pushing. CI runs the same checks on Linux, macOS and Windows.
4. Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages (`feat:`, `fix:`, `docs:` ...).

## Reporting bugs

Please include your pingboard version (`pingboard version`), OS, a minimal config that reproduces the problem, and the full output.
