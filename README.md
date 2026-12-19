<p align="center">
  <img src="assets/logo.png" alt="rex" width="320" />
</p>

<h3 align="center">run anything, know nothing.</h3>

<p align="center">
  <a href="https://github.com/avelino/awesome-go"><img src="https://awesome.re/mentioned-badge.svg" alt="Mentioned in Awesome Go"></a>
  <a href="https://github.com/croviatrust/rex/actions"><img src="https://github.com/croviatrust/rex/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://goreportcard.com/report/github.com/croviatrust/rex"><img src="https://goreportcard.com/badge/github.com/croviatrust/rex" alt="Go Report Card"></a>
  <a href="https://app.codecov.io/gh/croviatrust/rex"><img src="https://codecov.io/gh/croviatrust/rex/branch/main/graph/badge.svg" alt="Coverage"></a>
  <a href="https://github.com/croviatrust/rex/releases"><img src="https://img.shields.io/github/v/release/croviatrust/rex" alt="Release"></a>
  <a href="https://github.com/croviatrust/rex/blob/main/LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue" alt="License"></a>
</p>

<p align="center">
  <a href="#install">Install</a> •
  <a href="#demo">Demo</a> •
  <a href="#commands">Commands</a> •
  <a href="#supported-stacks">Stacks</a> •
  <a href="#how-it-works">How it works</a>
</p>

---

**rex** detects your project's stack and runs the right command. No config file. No README reading. No memorizing.

```bash
git clone https://github.com/someone/unknown-project
cd unknown-project
rex test
```

That's it. Works for Go, Node, Python, Rust, Java, Ruby, PHP, Zig, Elixir, Docker, Make, and Just projects.

## Demo

https://github.com/croviatrust/rex/releases/download/v0.2.0/demo.mp4

<details>
<summary>Text version</summary>

```
$ cd some-go-project/
$ rex

  🦖 some-go-project

  stack  go

  commands
    rex test   → go test ./...
    rex run    → go run ./cmd/server
    rex build  → go build ./...
    rex deps   → go mod download
    rex fmt    → gofmt -w .
    rex lint   → go vet ./...
    rex clean  → go clean -cache

$ rex test
→ go test ./...
ok   github.com/example/app   1.2s
```

```
$ cd some-node-project/
$ rex

  🦖 some-node-project

  stack  node + pnpm

  commands
    rex test   → pnpm test
    rex run    → pnpm run dev
    rex build  → pnpm run build
    rex deps   → pnpm install
    rex clean  → rm -rf node_modules dist .next .nuxt build out
```

</details>

## Install

```bash
# Homebrew (macOS/Linux)
brew tap rexrun-dev/tap && brew install rex

# Go
go install rexrun.dev/rex/cmd/rex@latest
```

Or download a binary from [Releases](https://github.com/croviatrust/rex/releases).

## Commands

| Command | What it does |
|---------|-------------|
| `rex` | Show project overview |
| `rex test` | Run tests |
| [`rex prove`](#does-the-test-catch-the-bug) | Replay one regression check on the base and candidate; isolate a smallest passing file set |
| `rex run` | Start the app / dev server |
| `rex build` | Build the project |
| `rex deps` | Install dependencies |
| `rex clean` | Remove build artifacts |
| `rex fresh` | clean → deps → build (the "I pulled and it broke" fix) |
| `rex fmt` | Format code |
| `rex lint` | Lint code |
| `rex watch [verb]` | Watch files and re-run on change (default: test) |
| `rex ci` | Generate GitHub Actions CI workflow for your stack |
| `rex docker` | Generate multi-stage Dockerfile for your stack |
| `rex compose` | Generate docker-compose.yml for your stack |
| `rex stats` | Show project report (files, lines, size) |
| `rex badge` | Generate README badge markdown |
| `rex clone <url>` | Clone + detect + install deps (URL to ready in one command) |
| `rex init` | Generate `rex.toml` from detected commands (commit for your team) |
| `rex completion` | Generate shell completions (bash/zsh/fish) |
| `rex doctor` | Diagnose environment issues |

### Flags

```bash
rex --list       # show all detected commands
rex --dry-run test  # show what would run without executing
rex test -- -v -run TestFoo  # pass extra args to underlying command
```

## Does the test catch the bug?

`rex test` tells you whether a suite passes today. `rex prove` also checks
whether the **same test file** catches the problem before the fix. Run from
the Git root of a **trusted** project. The default comparison is `HEAD`
versus the staged index; stage both the fix and its test first.

```bash
rex prove --test math/round_test.go --go TestRound --isolate --json
```

Try a real change from this repository with its history available:

```bash
rex prove --base 164c466^ --head 164c466 \
  --test internal/detect/detect_test.go --go TestDetectNodeScripts \
  --fail "run should follow the start script" --isolate
```

```text
base       fail (exit 1)
candidate  pass (exit 0)
candidate  pass (exit 0)
base       fail (exit 1)
subset ["README.md"]: fail fail
subset ["internal/detect/detect.go"]: pass pass
smallest passing set for this check: ["internal/detect/detect.go"]
red-green
```

Rex freezes both Git trees, overlays just the candidate test file onto
the base, and uses fresh temporary copies in both run orders. `--go`
checks a named top-level test's `go test -json -count=1` events. Add
`--fail` to require a particular failure message from that test.

For other runners, supply two distinct literal output markers and a
focused command after `--` (no shell). Without a command Rex detects
`test` on the base and reuses that invocation. Choose markers specific
to the assertion and to a real passing run, not generic log messages.

```bash
rex prove --test tests/total.js --fail "expected 30, got 36" \
  --pass "total verified" -- node tests/total.js
```

Only `red-green` exits zero. `already-green` means the check passed even
without the fix; `still-red` and `regression` mean the candidate failed.
`inconsistent` means repeated results differed. Missing or ambiguous
signals, skipped Go tests, timeouts (`--timeout`, default 2m per run)
and output over 4 MiB per run are `inconclusive`. `--json` writes one
report to stdout with tree and test blob IDs, no raw test logs.

`--isolate` tries subsets of the other changed paths in increasing size,
twice per subset (up to four paths, 32 executions total). It returns
one smallest passing set, not necessarily the only one. An inconclusive
subset stops the search. Never discard the rest of a patch on this
evidence alone: results concern one check in this environment, not the
full suite, correctness, or absence of flakiness.

**Not a sandbox.** Tests run as you, with your environment, network,
and shared tool caches. Use an isolated runner for untrusted code.
Copies contain regular Git blobs only: no `.git`, ignored dependencies,
unstaged edits, filter expansion or `.env` auto-loading. Trees with
symlinks or submodules are rejected. Install required tools separately.

## Supported Stacks

| Stack | Package managers | Detection |
|-------|-----------------|-----------|
| **Go** | go modules | `go.mod` |
| **Node** | npm, pnpm, yarn, bun | `package.json` + lockfile |
| **Python** | pip, uv, poetry, pipenv | `pyproject.toml`, `requirements.txt`, `setup.py` |
| **Rust** | cargo | `Cargo.toml` |
| **PHP** | composer | `composer.json` (detects Laravel via `artisan`) |
| **Ruby** | bundler | `Gemfile` (detects Rails via `app/` + `config/`) |
| **Java** | maven, gradle | `pom.xml`, `build.gradle` (uses wrapper if present) |
| **Zig** | zig | `build.zig` |
| **Elixir** | mix | `mix.exs` (detects Phoenix via `assets/`) |
| **Docker** | docker compose | `docker-compose.yml`, `compose.yml` |
| **Make** | — | `Makefile` |
| **Just** | — | `Justfile` |

Rex reads existing task runners first. If your project has a Makefile, Justfile, or Taskfile, those take priority. A Makefile target with prerequisites (`test: deps`) counts. In a Node project a verb is offered only when `package.json` has that script: `dev`, or else `start`.

### Monorepo support

Rex auto-detects monorepos (packages/, apps/, services/ etc.) and shows all sub-projects:

```
$ rex

  🦖 my-monorepo (monorepo)

  workspace  3 sub-projects detected

    packages/api         → node + pnpm
    packages/web         → node + pnpm
    services/auth        → go

  hint: cd into a sub-project, then use rex test
```

## How It Works

1. **Detect** — Rex looks at your project root for known files (`go.mod`, `package.json`, `Cargo.toml`, etc.)
2. **Resolve** — It maps standard verbs (test, run, build...) to the correct command for your stack
3. **Execute** — It runs the command with full stdio passthrough and correct exit codes

No config needed. No lock-in. No magic.

### Priority chain

```
1. Justfile / Makefile / Taskfile (task runner overrides)
2. package.json scripts / Cargo.toml / go.mod (ecosystem)
3. Language heuristics (fallback)
```

If a Makefile defines a `test` target, `rex test` runs `make test` — even in a Go project. Rex respects what's already there.

## Philosophy

- **Zero config** — works out of the box, in any repo
- **Transparent** — always shows what it will run (the `→` line)
- **Fast** — single binary, <50ms startup, no network calls
- **Composable** — correct exit codes, works in CI pipelines
- **Non-invasive** — creates no files, modifies nothing
- **Watch mode** — `rex watch` re-runs on file change
- **`.env` loading** — auto-loads `.env` before commands

## Optional: `rex.toml`

For repos that want to pin commands explicitly:

```toml
[commands]
test = "go test -race -count=1 ./..."
run = "air"
build = "goreleaser build --snapshot"
```

Generate one automatically:

```bash
rex init
# ✓ created rex.toml (go project)
# hint: edit commands to customize, then commit for your team
```

Rex uses this first when present. Your team always gets the right command.

## CI Usage

```yaml
# GitHub Actions
- run: rex test

# That's it. Works for any stack.
```

## Contributing

```bash
git clone https://github.com/croviatrust/rex
cd rex
rex test  # yes, rex tests itself 🦖
```

## License

Apache 2.0
