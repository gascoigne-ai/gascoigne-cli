# 🌘 gascoigne

**Your agent reads less. Every original stays one command away.**

Your coding agent pays for every line a command prints, on every turn that follows. gascoigne
shortens command output, tool results and web pages before they reach the model, keeps the lines
the agent acts on, and stores each original locally.

**70–99% fewer tokens on noisy output** (test runs, logs, `kubectl` and `terraform` dumps) ·
**4–27% less tool output in a whole coding session** (median 10%) · every original recoverable
byte for byte · one static binary, no cgo, no services

`claude · codex · gemini · opencode · pi · cursor` · `16 families` · `150+ tools & formats`

---

## Try it

```sh
go install github.com/gascoigne-ai/gascoigne-cli/cmd/gascoigne@latest && gascoigne wrap claude
```

Claude Code starts with gascoigne in place for this run. No config files touched, nothing to
undo: quit the agent and it is gone. Swap `claude` for `codex`, `gemini`, `opencode` or `pi`.
Like it? `gascoigne install claude` keeps it on for the project; `gascoigne unwrap` removes it.

Prebuilt binaries and other install options: [getting started](docs/getting-started.md#install).
Per-agent details (Cursor, MCP servers, LLM proxy): [agents](docs/agents.md).

## What the agent sees

A test hangs and Go prints a 421-line goroutine dump (7,478 tokens). The agent reads this instead:

```console
$ gascoigne exec -- go test ./sync/
[paths: §1=/home/user/src/shop/sync]
panic: test timed out after 10m0s
	running tests:
		TestSyncOrders (10m0s)

goroutine 18 [select, 9 minutes]:
example.com/shop/sync.(*Syncer).Run(0xc0001c4000, {0x71c5a8, 0xc0001b6000})
	§1/syncer.go:74 +0x1b8
example.com/shop/sync.TestSyncOrders(0xc0001a69c0)
	§1/syncer_test.go:31 +0x2f1

goroutine 60 [chan receive, 9 minutes]: +39 more on this stack: 61 62 63 64 65 66 67 68 69 70 …29 more
example.com/shop/sync.(*worker).loop(0xc000200000)
	§1/worker.go:52 +0x7c

… 13 standard library frames omitted
FAIL	example.com/shop/sync	600.021s
[raw:17415a92]
```

95% fewer tokens, and the cause is still visible: the test is stuck in `Syncer.Run`, 40 workers
wait on a channel. Need the rest? The agent asks for it:

```sh
gascoigne raw 17415a92 -grep 'goroutine 7[0-9] ' -C 1
```

This is a good case, not a typical one: 61 of 437 eval cases shrink by more than 90%. A source
diff or a short search result barely changes.

## How much it saves

It depends on how noisy the output is. From `make eval`, on sanitized sample outputs, not live
sessions:

| Suite | Cases | Tokens removed |
|---|--:|--:|
| Fixtures: go, pytest, git, rg, npm, kubectl, terraform, aws… | 437 | **80.9%** in total (2,425,297 → 463,778); median case 62.1% |
| Needles: outputs with planted errors and anomalies | 88 | **62.5%**, every needle still found |
| MCP: tool results through `mcp-proxy` | 9 | **72.3%** |
| Live: commands run now in this repo | 12 | **75.0%** |
| Scale: synthetic logs up to 2M tokens | 11 | **99.6%** (6.6M → 24k) |

Read the 80.9% with care. It is weighted by tokens: the 33 outputs of 20,000+ tokens hold 54% of
all tokens, so a few huge noisy outputs dominate it. The median case saves 62.1% (74.3% for
outputs of 1,000+ tokens), and 25 cases pass through unchanged. In the author's own coding
sessions (an earlier version) tool output was 4–27% smaller, median 10%, because tool output is
only part of what the model reads each turn. `gascoigne gain` shows your own numbers, and
`gascoigne dashboard` shows them live.

<sub>Tokens are a BPE-style estimate, within ~10% of a real tokenizer · fixtures in <code>testdata/eval</code>, run <code>make eval</code> to reproduce · per-output results: <a href="docs/development.md#sample-results">sample results</a> · what saved tokens are worth: <a href="docs/cost.md">cost</a></sub>

## What it guarantees

- **Lossless by retrieval**: originals go to a local sqlite ledger first; every optimized output
  carries its `raw` id.
- **Deterministic**: same input, same output, so prompt caches stay warm.
- **Edit-safe source**: source files only lose whole lines, and every gap names its original lines.
- **Local**: ledger and dashboard stay on your machine. The one exception is a read, at most every
  15 minutes, of a small release file from the project website ([release notice](docs/agents.md#release-notice)).

## Documentation

All guides: [`docs/`](docs/README.md).

| Page | Read it when you want to |
|---|---|
| [Getting started](docs/getting-started.md) | install, run a first command, see savings |
| [Agents](docs/agents.md) | hook up Claude Code, Codex, Gemini, opencode, pi or Cursor |
| [MCP](docs/mcp.md) | use `fetch`, `compress`, `show`, `retrieve`, or shorten another MCP server |
| [CLI reference](docs/cli.md) | look up a command or flag |
| [Configuration](docs/configuration.md) | change limits, routes and pipelines |
| [Families](docs/families.md), [source files](docs/source-files.md) | know what happens to test, build, git, log, k8s… output and code |
| [Ledger](docs/ledger.md) | get originals back, read `gain`, use the dashboard |
| [Cost](docs/cost.md) | see what saved tokens are worth per model |
| [Prose compression](docs/prose-model.md) | try the experimental local model (off by default) |
| [Architecture](docs/architecture.md), [extending](docs/extending.md), [development](docs/development.md) | work on gascoigne |

## Develop

```sh
make check    # gofmt, vet, import boundaries, tests
make eval     # token savings and fact retention on fixtures
```

Contributing: [CONTRIBUTING.md](CONTRIBUTING.md). Agent rules live in [`.harness/`](.harness/README.md).

## License

[Apache License 2.0](LICENSE).
