# Ledger (gorm + sqlite, `extension/ledger`)

## Model (the `component` contract)

| Type | Values | Rule |
|---|---|---|
| `Outcome` | `optimized`, `unchanged`, `bypassed`, `error`, `rerequested` | of `Event.Outcome` and `Stat.Outcome` (set for `ByReason` and `ByFamilyOutcome`, empty otherwise) |
| `Grouping` | the `By*` constants; empty = `ByRoute` | `StatsQuery.By`. Boundaries (`gain -by`, MCP `stats`, `inproc.StatsQuery.By`) convert the string; the ledger refuses an unknown one when asked (`stats: unknown grouping "x"`), and `inproc` earlier (`ErrBadQuery`) |
| `FailureReason` | open set; `ReasonError`, `ReasonRawRequested`, `ReasonManual` are the ones code sets or acts on | `MarkFailure` and `FailureInfo.Reason`. `gascoigne fail -reason` takes free text and existing rows hold anything, so nothing validates it |

Types only: the database columns, `user_version` and every JSON shape are plain strings as before.
Wire types (`mcptool.StatsReport`, `StatsJSON`, `inproc.StatsQuery`, `inproc.Run`) and database rows
stay `string` and convert at the edge.

Ports, by what each caller uses:

| Caller | Methods | Takes |
|---|---|---|
| pipeline (`internal/service`) | writes: `SaveRaw`, `Record`, `MarkFailure` | `Ledger` |
| `history` filter | reads: `Failures`, `Stats` | `Ledger` |
| retrieve (`mcptool.Original`) | `GetRaw`, then `MarkFailure` on a whole read | `Ledger` |
| reports (`mcptool.BuildOverview`, `BuildCosts`, `AddStats`) | `Stats` only | `StatsSource` |
| CLI, dashboard, `inproc` | more than the contract has | `*ledger.Ledger` |

`Ledger` is one composite that embeds `StatsSource{Stats}`, the one subset a caller needs whole.
Rejected: splitting it into `RawStore` (`SaveRaw`, `GetRaw`), `Recorder` (`Record`, `MarkFailure`,
`Failures`) and `StatsSource`. The first two match no caller: the pipeline, retrieve and the history
filter each cross the lines, so each would still take the composite. Revisit when a caller needs
exactly another subset, or a second implementation provides only part of the contract.

## Storage

- Pure-Go driver (`gormlite`), WAL mode, busy timeout 5 s.
- **Memory mode** (`memory: true`, `path: ":memory:"` or `GASCOIGNE_LEDGER=:memory:`): the same schema and
  queries on a private sqlite `:memory:` database, held to one pooled connection that never expires.
  Nothing touches disk, all is gone at exit, `Path()` reports `:memory:`. Originals are capped at
  `memory_max_bytes` (gzip size, default 64 MiB): `SaveRaw` evicts the oldest, never the one just saved.
  For embedders (SDK) that want the numbers of one run; the CLI does not start the background server for
  it, since another process could not share the ledger.
- Gorm models in `models.go`; `AutoMigrate` on Start adds new tables, columns and indexes.
  Renames, drops or type changes need an explicit migration step: ask first.

| Table | Holds |
|---|---|
| `events` | every trip: route, tokens, outcome, `session`, `command`, `reason`, bypassing `filter`, detected `type` (`fs/code`; several blocks = sorted distinct types joined with `+`, same shape as a step's dialect; empty = unknown). `type` is read once after the filters, before optimizers rewrite block types, and set on filter-bypassed runs too. Added by `AutoMigrate` as a text column default empty: old rows and hook events (`posthook.go` does not set it) stay empty, shown as `-`; no backfill, no `user_version` bump. Quote it as `events."type"` in raw SQL. `exit_code`, `run_ms` and `cwd` describe the command, not the pipeline: `execreceiver` sets payload attrs `exit`, `run_ms`, `cwd` (`payload.AttrExit` …), the pipeline parses them into `component.Event.ExitCode` / `Run` (pointers) / `Cwd`. `exit_code` and `run_ms` are nullable: NULL = unknown (hook and cli events never see the command end, `exec -w` cycles are processed while it runs, rows from before the columns); a non-numeric attr reads as unknown. `cwd` is empty when unknown. `duration_ms` stays the pipeline's own time. Added by `AutoMigrate`, no backfill, no `user_version` bump |

Structure choice for `type`: a plain column on `events`, grouped by scan (access pattern: group and filter by pipeline, no per-type lookup), over a side table or parsing `reason` (rejected: a join for one value per run; `reason` is free text). Revisit when a run needs several typed parts queried separately (then a per-block table).

**Rerequested**: an `optimized` event becomes `rerequested` when the agent then asks for the original: a full fetch (`MarkFailure` with `raw_requested` marks the source's latest optimized run) or a raw rerun (`Record` of a bypass with a `raw requested` reason marks the earlier optimized run of that source and session). `migrateRerequested` applies this once to old data (`user_version` 2). Stats count a rerequested run as the agent read it: the optimized result plus the original (out = out + raw), so savings net out the give-back; `Ledger.Impact` / `GET /api/impact` split gross savings and give-back per day for the dashboard chart. The dashboard's Raw filter is the other case: a raw request with no earlier run of that source.
| `steps` | per event, each optimizer that changed tokens: optimizer, family, tokens before/after |
| `raw` | originals, gzip-compressed (plain JSON rows from before still read); TTL-pruned. `gascoigne flush [-older]` / `POST /api/flush` delete and VACUUM |
| `daily_stats`, `daily_step_stats` | totals of runs and steps pruned at `events_ttl`, per local day and agent, model, command, route, outcome (steps: optimizer, family, dialect; `rollup.go`). Added in the same transaction that deletes the runs; no session or reason; `Ledger.Stats` merges them into every grouping that has them (not with `-pipeline` or `-by pipeline\|type`), a `-since` inside a rolled-up day counts the whole day. Pruned at `rollup_ttl` (0, forever) |
| `failures` | per-key failure count |
| `tool_stats` | per day, agent, MCP server, tool: definition tokens (last listing that day) and calls. Written by `mcp-proxy` through the optional `mcptool.ToolStatRecorder` (not a `component/` contract); pruned at `stats_ttl` (1 y). Direct servers' calls are the hook's events whose command is the tool name |
| `usage` | per proxied API request: agent, model, input, cache read/write and output tokens as the provider billed them |

`gascoigne raw <id>` prints a whole original of 2000+ tokens (estimate) after a one-line header `[gascoigne: N tokens; -grep RE, -lines A-B, -query WORDS read part]`, so the agent sees the cost and can read part next time. The full text still follows; partial reads (`-grep`, `-lines`, `-query`) and the MCP `retrieve` tool get no header.

Retention (pruned once, when the ledger starts): `raw` at `raw_ttl` (30 d), `events` with their `steps`, `usage` and `failures` at `events_ttl` (1 y), `tool_stats` at `stats_ttl` (1 y), `daily_stats` / `daily_step_stats` at `rollup_ttl` (forever); `0` keeps forever.

**Raw ids** are sha256 prefixes of the original's text, attrs aside: the same output from two
sessions is stored once. 8 hex digits, unless that prefix holds another text (then 12, 16, 64):
~7 fewer tokens in every hint, still content-addressed and unique. The optimized text of an
original is kept once, the first shown: a later run of it may be folded by `rerun` against that
text, and a stored pointer would leave nothing to compare with.

**Source keys** over 200 bytes (whole command lines, heredocs) are stored as a 160-byte prefix +
`…#<hash>` (`keys.go` `storedKey`, applied by every method). Ledgers from before were converted
once (`PRAGMA user_version` 1) and vacuumed: 22 MB → 6 MB on a real one, mostly the key index.

## Identity and sessions

- `-session ID`, `-agent NAME`, `-model NAME` on any command (env `GASCOIGNE_SESSION`,
  `GASCOIGNE_AGENT`, `GASCOIGNE_MODEL`) tag events.
- MCP: agent defaults to the client's name (clientInfo); model only when given. Session: explicit
  `-session`, else the MCP transport session id, else one id per server run.
- Hooks record the model from the tail of `transcript_path` (`transcriptModel`, `-model` in the
  rewrite).
- `events.command` is normalized via `detect.Command`, else MCP tool + URL host.

## Lessons: `gascoigne learn` (`learn.go`, experimental)

Reads the newest runs (default 30 days, 5000) and finds two habits, each in at least two
sessions: `rerun` (the same key shortened with a hint three or more times in a session: the agent
runs the command again instead of `gascoigne raw <id> -grep`) and `big` (output of 1500+ tokens
that no optimizer shortened). Proposed lines are deterministic, at most 10, printed by default;
`-apply` writes a marked block (`<!-- gascoigne:learned:start/end -->`) to `CLAUDE.local.md` or
`-target`, `-remove` takes it out (the file goes if nothing else is in it). Proxy folds do not
count. Nothing is written otherwise. With `learn` enabled, a SessionStart hook (not compact or clear)
also adds the top lesson as one note (`learnNudge`, default ledger, last 30 days, read only), so the
habit is named where it starts; compare the `big` count of that command in `learn` before and after.

## Reports: `gascoigne gain`

| Command | Shows |
|---|---|
| `gain` | essentials (`-full` for all of this): totals line; last 7 days trend (quiet days shown); by agent; by model (once recorded); by outcome (optimized/unchanged/bypassed/error, with tokens and share of input); by command (`go test`, `git log`, `fetch go.dev`); by optimizer (with family); skipped / failed / unchanged with reasons; count of failing sources |
| `gain -by day\|week\|month` | trend, oldest first, bars scaled to the best period |
| `gain -by agent\|model\|session\|command\|optimizer\|family\|outcome\|reason\|route\|pipeline\|type` | one grouping; `pipeline` and `type` read live events only (the daily totals keep neither, so the pruned history is not merged, same as session and reason) |
| `gain -failures` | sources that bypass optimization after going bad |
| `gain` (essentials: `minimalSections` = trend, agent, command, failing), `-full`, `-show a,b`, `-hide a,b` | overview sections by name (`overviewSections` in `render_overview.go`: one table row per section, so a new section is a row); the totals header always prints; refused with `-by` |
| `-top N` (10; 0 all), `-sort saved\|runs\|in\|pct\|name`, `-min-tokens N` | rows of every grouped table (`gainView.rows`, `gainview.go`); a dim note counts the rows cut; trends stay chronological |
| `-csv` | with `-by` or `-failures`: header row, plain numbers, total row last (`statsCSV`); not with `-json`, `-oneline` or the overview |
| filters, any view | `-session`, `-agent`, `-model`, `-pipeline NAME[,NAME]` (`events.pipeline IN`, names trimmed, not checked against config; live events only, so rolled-up days are left out while it is set), `-since 7d\|4w\|6mo\|24h` (combine freely); also `-all`, `-json`. `gain -pipeline exec,hook -by command` keeps eval, cli and proxy traffic out of a real-usage reading |

- The overview ends with `estimates` (`Overview.Estimates`, JSON `estimates`, MCP `stats`): what
  is estimated and how (tokens.Estimate error, cost factors and rereads, image pixels/750, tool
  sets counted once), so totals are not read as billing.
- Terminal output (`cmd/gascoigne/render.go`, `render_overview.go`, `render_usage.go`): human token counts, savings/share bars, colors by
  saved % (green ≥ 60, yellow ≥ 30, red). `-color auto|always|never`; auto honors `NO_COLOR` and
  TTY detection.
- MCP `stats {by?, session?, format?: json}` stays plain text (no ANSI or bars: they cost the
  agent tokens) and defaults to the overview of the calling session (`session: all` for every
  session).

## Cost (`internal/cost/`, `mcptool.BuildCosts`, docs/cost.md)

saved tokens × tokenizer factor × (first read + rereads), per agent and model:
- tokenizer factor: claude 1.58 (measured from transcripts), legacy 1.25, gemini 0.79, o200k 1
- first read: cache write or input price; then `rereads` (measured median 110 later requests in
  context) × cache read price; 0.8% misses at write price
- runs without a model use `cost.AgentModels` (marked assumed)
- prices are the providers' official list prices (`cost.PriceSources`, `cost.PricesChecked`);
  `Costs.Pricing` carries that basis into the overview JSON, `estimates` and the dashboard
- **User pricing** (`internal/pricing`, `cmd/gascoigne/pricing*.go`, `gascoigne pricing`, `prefs.pricing`): billing mode
  and prices from four layers over the built-in table, per model id static > json > api > script > built-in
  (`cost.SetOverrides`, `cost.LookupSource` gives the source; `Costs.Savings[].Source`).
  - `billing` is `auto` (default), `api` or `subscription`. Forced `subscription`: `BuildCosts` returns no dollars (`Billing`,
    empty `Savings`), so the Costs page, `gain`, the one-line status, MCP `stats` show tokens only; `usageTable` drops
    its cost column. `auto` asks `cost.BillingOf(agent)` per agent (`cmd/gascoigne/billing.go`, `detectBilling`): an agent on a plan
    is left out of the dollars (`Costs.SubscriptionAgents`, `Billing` is `mixed` when others remain, `subscription` when none do).
    Detection reads only whether a key variable is set and which sign-in file exists, never a secret: claude = `CLAUDE_CODE_USE_BEDROCK`
    / `_VERTEX` / `_FOUNDRY`, `ANTHROPIC_API_KEY` / `_AUTH_TOKEN` or an `apiKeyHelper` in settings.json mean API, else
    `claudeAiOauth` in `.credentials.json` or `oauthAccount` in `~/.claude.json` mean a plan; codex = `OPENAI_API_KEY` (env or
    auth.json) API, `tokens` in auth.json a ChatGPT plan; gemini = key variables API, `oauth_creds.json` a Google sign-in; cursor is
    a plan; any other agent is API, since nothing says otherwise. The checks run per call, so a new sign-in counts at once.
  - Price sheet JSON `{"version":1,"models":{"<id>":{"in","out","cache_read"?,"cache_write"?,"tokenizer"?}}}`, dollars per million
    tokens (`cost.ParsePrices`; `in` and `out` required, cache prices default to `in`, tokenizer to `o200k`; unknown fields,
    negative prices and a newer `version` are refused, the error names the source).
  - `file`: read each load, or with a translator cached by file size and mtime. `url`: GET, cached in the state dir
    (`prices-cache.json`) for `ttl`, ETag / If-Modified-Since, body capped at 1 MiB, header from the env var named by `header_env`.
    `translate`: user command (argv split by `pricing.SplitArgs`, no shell) with the file or response on stdin, or alone as a
    source; stdout is a sheet, capped 1 MiB, `timeout` (default 10 s); stderr shown in the error.
  - Refresh is never in a request path: `cost.SetLoader` loads the cache when something first prices (`applyPricing`), a stale
    layer starts a detached `gascoigne pricing refresh -auto`, the server's `watchPricing` runs what is due every 10 min.
    `prices.lock` makes concurrent processes run it once. `ttl` default 24 h, minimum 1 h (lower is raised with a warning),
    `0`/`manual` = only "run now". A failure keeps the layer's last good sheet and retries after 1 h; the error shows in
    `gascoigne pricing` and on the Costs page.
  - Where it is set: billing, the refresh interval and the static prices on the setup page's Costs section (`pricingForm`: `ttl` and
    `prices` only, validated all-or-nothing, saved with the answers), everything on the terminal with `gascoigne pricing set`. The
    file, URL, header variable, command and time limit are terminal-only: setup's one-time token is minted by `POST /api/setup/link`,
    which has no login, so any local user can hold one, and these read files, reach the network or run a program. A setup body that
    names one is a 400 (`DisallowUnknownFields`), saving the form keeps what the terminal set, and the page shows only which are in
    use (`pricingSources`), never the values. The dashboard changes no setting either: the Costs page shows the state,
    `POST /api/pricing/refresh` runs the sources already configured, and a button opens setup. A project `.gascoigne.yaml` has no way
    to set any of it. CodeQL (go/command-injection, request-forgery, path-injection) flagged the old form; the sinks are also hardened
    for terminal-set values: `readSheet` (regular file, at most 1 MiB), `checkURL` / `redirectPolicy` (http(s) only, no credentials in the
    address, at most 3 redirects, never https to http), `exec.LookPath` on the command.
  - The SDK has no pricing: it reads token counts only (`/sdk/v1/stats`, `/recent`).

## Skip reasons

Every run that is not optimized records a factual reason (`events.reason`), shown per component
and command in the overview's SKIPPED / FAILED / UNCHANGED sections and in JSON. `gain -by reason`
lists these groups alone.

| Source | Example reason |
|---|---|
| bypass | `raw requested: attr raw=true` or `env GASCOIGNE_RAW=1` |
| minsize | `45 tokens < min_tokens 200` |
| history | `<key> failed N× (max_failures M), last: <reason> at <time>; reset: gascoigne forget <key>` |
| optimizer error | first line of the error |
| ledger failure | `save original: …` |
| unchanged | optimizer note (e.g. `cat: 590 tokens < clean_min_tokens 800`) or `no optimizer changed it`, plus the detected types (which content lacks an optimizer) |

Filters and no-op optimizers explain themselves via the `skip_reason` attr (`payload.AttrSkip`).

## Failure history

Signals → `MarkFailure(key, reason)`: optimizer error (`error`), agent fetched the raw original
(`raw_requested`), `gascoigne fail` (`manual`, or the free text of `-reason`). The `history` filter first marks a key `level=gentle` from `gentle_after` (1) failures, or every key of a family whose runs were fetched raw in `family_rerequest_rate` (0.3) of at least `family_min_runs` (20) runs within `family_window` (7 d; `Stats` by `family_outcome`, cached a minute), which the `gentle` route in `router.routes` matches (chain of `*/gentle` instances with wider caps, defined in `optimizers`; a pipeline that lists `log` also runs `log/gentle`), and bypasses it once
`count >= max_failures` and its last failure is younger than `failure_ttl` (24h; 0 never expires). A fetch URL whose last failure was `raw_requested` needs `fetch_max_failures` (3): a doc page is read whole by design. `gain -failures` shows the raw tokens passed since the last failure (history-bypassed runs of the key). `gascoigne forget <key>` resets it. `recover_after` (3) optimized runs of a key in a row (counted in `failures.ok`, reset by a new failure) drop its count by one, so a source the agent no longer re-fetches leaves the gentle route.
