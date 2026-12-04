# Backlog

Open ideas, measured results and dropped ideas. Not loaded into every request: read it before
proposing or retrying an optimization, or picking work that has no task yet. Everything under
"Measured" and "Tried and dropped" was measured: don't retry without new data. Work for the
autonomous loop goes in `tasks/`; the practices every change should follow are in
`recommendations.md`.

## Open
- Code review audit (2026-12-03), findings below the fix threshold (score = frequency x impact, where rated):
  - Sync note lost on UserPromptSubmit (`cmd/gascoigne/hook.go:66-67`), 2 x 2 = 4. Not fixed: the sync and
    `checkReleaseQuick` on prompt are intended (`architecture/hooks.md:32-38`); only the wording is dropped. Do not
    skip `sessionNotes`: that removes the autosync. Retry: if fixed later, add the note to `promptHook`'s
    `additionalContext`.
  - Shell branch of `optimizeHook` lacks the blank and `hint.Re` guard (`cmd/gascoigne/hook.go:188-193` vs
    `cmd/gascoigne/posthook.go:176`), 2 x 2 = 4. Not fixed: Codex only, and it needs shell output that holds a
    stray `[raw:id]`. Retry: when such output shows up; a blank-text test passes today, only a hinted-text test fails.
  - Fold "orphan" raw row (`receiver/httpproxyreceiver/fold.go:214-221`), 3 x 1 = 3. Not a bug: the row backs
    the fold event's `RawID` and the `[raw:id]` hint, which `retrieve` resolves and the dashboard shows
    (`probe` skips fold events). Reusing the earlier id would not work: `saveOutput` keeps the first output
    (`extension/ledger/ledger.go:406-414`). Retry: none.
  - `time.Now()` in `SaveRaw` (lines 195, 208) and `MarkFailure` (line 374) of `extension/ledger/ledger.go`,
    1 x 2 = 2. Not fixed: `l.now` differs from `time.Now` only in tests. Retry: fold into the next task that needs a
    fake clock on `raw`. The proposed gzip `Close` change is a no-op: `io.ReadAll` reaches EOF, where the CRC is
    already checked.
  - `values[0]` in `embedjson.value` (`optimizer/embedjsonoptimizer/embedjson.go:75`), 1 x 3 = 3. Not fixed:
    unreachable, since `Spans` returns only valid `{` or `[` values. Retry: if `value` gets another caller.
  - Transcript tail read twice per hook (`cmd/gascoigne/hook.go:72` `adoptEvent` -> `transcriptModel`, and `:76`
    `transcriptEnd`), score under 1. Not fixed: one extra 256 KB page-cache read. Retry: only with a benchmark
    showing over 1 ms per hook.
  - `holds` unpacks the stored payload on every duplicate save (`extension/ledger/ledger.go:215-230`),
    unmeasured. Not fixed: a `sum` column changes the persisted format (USER DECISION). Retry: first add a
    duplicate-save benchmark to `SUITES=ledger make eval`.
  - Fold computed when `ledger == nil` (`receiver/httpproxyreceiver/results.go:34`,
    `receiver/httpproxyreceiver/fold.go:186`), 1 x 1 = 1. Not fixed: score too low. Retry: if ever done, use
    `touch = !skip && r.ledger != nil`, so state is still remembered.
  - OpenAI and Gemini images in `shrinkImages`: a feature, not a fix. Retry: needs real captured requests as
    fixtures (USER DECISION).
  - Schema dedupe. Not done: description trimming gave 1% (Measured, `backlog.md:129-135`); the bigger lever is
    deferred tools (`backlog.md:118`). Retry: after counting repeated subschemas on real tool sets, then
    `SUITES=mcp make eval`.
  - Import-block fold in `catoptimizer`. Not done: adding an import is a common edit, and text with holes breaks
    Edit anchors (`backlog.md:142-145`, `backlog.md:114`). Retry: needs a paid edit-task A/B (USER DECISION).
  - PNG metadata strip: rejected. Image tokens are pixels / 750 (`architecture/llm-proxy.md:71-73`), so bytes
    cost nothing, and downscaled images are re-encoded already. Retry: none.
  - Token-budget MCP mode. Not done: `max_tools` already caps the list (`configs/default.yaml:12`,
    `architecture/mcp.md:49`), and `decisions.md:128` rejects a knob per threshold. Retry: with the
    deferred-tools A/B.
- Simplify audit (2026-11-18), findings not queued as tasks:
  - `internal/cost` keeps package-level state (`SetLoader`, `SetOverrides`, `SetBilling`, `SetDetector`),
    against the no-global-state rule. The fix threads a `cost.Table` through about 17 `cmd/gascoigne` files,
    `internal/mcptool` and `inproc`: needs user approval first.
  - Do not merge `jsonoptimizer` into `dataoptimizer`: `json` and `json/gentle` are user config keys
    (`configs/default.yaml`). The same verdict on the web engines is reversed: they are one `weboptimizer`
    with a config migration (`decisions.md`).
  - `internal/prose/install.go` uses `http.DefaultClient` without a timeout (frequency 2 x impact 3, left alone).
  - `internal/compress/probe` and `symbols` each have one importer outside the optimizers; leave until a
    second appears. Keep `cost` and `pricing` apart (network and cache vs pure tables), `internal/hint`
    separate from `service` (components may not import the engine), `internal/mcpmock` named in `rules.md`.
- State-machine audit (2026-11-16), rated frequency x impact below 5, so left alone until a failing run shows
  otherwise:
  - MCP login after a good login: a later 401 (dead refresh token) reaches the agent as a tool error and the
    login tool does not come back. `mcpauth.NewHandler` refreshes tokens, so it needs a dead refresh token;
    not reproduced yet. `finishLogin` also builds its own `unauthorized` flag, never read; share `Run`'s flag
    if this is ever fixed.
  - Server stop reason (`cmd/gascoigne/server.go`): `rebuilt` can be set while an idle exit wins the race, so
    the exit is reported as a new build. Harmless: a changed binary should be restarted anyway.
- Dialects the dialect-coverage cases (`testdata/eval`) show saving nothing (0% on 60-130 line fixtures): `search/git-grep`,
  `table/ss`, `table/sys` (lsmod), `build/fmt` (cargo fmt --check), `build/php` (phpstan), `test/catch`, `test/minitest`
  (the last two under the 200-token floor).
- `pkg/tree` covers npm ls, pnpm list/why, pipdeptree, uv tree, poetry show --tree (real fixtures in
  `testdata/eval/pkg`). Still unrouted for lack of real output: `cargo tree`, `gradle dependencies`,
  `composer show --tree`, `yarn why` (berry). Capture each, add the command to the `pkg/tree` row in
  `internal/detect/rows_pkg.go` plus an eval case. Gradle's `+---`/`\---` glyphs and `->` resolution marks and
  composer's `|--` are already read by the glyph parser, untested. `pkg/gomodgraph` saves ~40% on this repo's small
  graph; a graph of hundreds of modules is untested.
- Real fixtures to replace synthetic ones once tools are at hand: terraform/tofu, pulumi, cdk,
  helm diff, kubectl, aws/gcloud/az, mysql, gh (authenticated). Per change: case savings up,
  `keep` strings intact, goldens reviewed.
- Usage: compare measured input with tokens saved per agent (the 1h vs 5-minute cache-write split is done).

- Continuity snapshot (`experimental: [continuity]`): the A/B is built, not run (costs up to $5 a run):
  `AB_BUDGET_USD=5 AB_CLAUDE_ENV=CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000 AB_TAG=base .harness/scripts/ab.sh -a on -r 5 compact-continue`,
  then again with `AB_EXPERIMENTAL=continuity AB_TAG=continuity`. Compare pass rate, cost and turns of arms
  `on-base` and `on-continuity`; runs with 0 compactions do not count. Pilot (2026-10-30): a run takes about 8
  minutes and $3 (about 160 reads, one per turn: several per turn make the context refill and Claude Code stops with
  "Autocompact is thrashing"). One base run passed with 9 compactions; no run with `continuity` finished, so it is
  still unmeasured. Not run further: two runs per arm are too noisy to settle it. Note the task's answer survives most
  summaries (the snapshot lists only the agent's own calls, never read results), so expect a small effect: a
  null result means keep it experimental or drop it.

- `learn` (experimental): the two habits are the ones the ledger can show; value on real ledgers is
  unmeasured (do the proposed lines change agent behavior?). Failed-command repeats need the exit code,
  which events do not record.

- Hooks: check whether Cursor has a result-replacement hook; the coverage table in `architecture/hooks.md` marks it as
  unverified. (Also open: whether subagent tool calls reach hooks in codex and gemini. Claude subagent tool calls do reach gascoigne's hooks: verified on 13 subagent transcripts.)

- Web pages: article benchmark (`.harness/scripts/html-bench.sh`, 181 pages) at recall 98.8%, precision 64.5% after
  link-dense blocks are dropped. Remaining misses: share bars and footers outside `<footer>`, and link lists of
  long titles that are chrome; the thresholds are in `internal/compress/htmlx/dense.go`.

- Token-saving ideas from the 2026-10-12 ideation pass (score out of 25 in brackets; tasks 040-054
  hold the top ones). Measure each with `ab.sh`, `replay` or `make eval` before keeping it:
  - Deferred on 2026-10-12 because they need paid A/B runs or can break a flow; each had a task that
    was removed (see git history of `.harness/tasks/`): Read size guard [20] (a deny can break Edit
    flows); Read result replacement [18] (first check whether Claude Code accepts replaced Read
    output); cheaper-model exploration agent [19]; repo map at SessionStart [18]; intent-aware query
    for tool results [18]; page outline first for `fetch` [18] (the agent gets less than the page).
    Retry when an A/B budget exists, cheapest first.
  - Cold-cache history diet [17]: shrink old tool results only on requests whose prefix is rewritten
    anyway (after the TTL, compaction, or a changed system prompt or tool set); warm requests stay
    byte-identical. Measure cold vs warm cost with `replay`. Share and upper bound: see "Cold-cache history
    share" under Measured.
  - Stronger default truncation [16]: `truncate.max_tokens` 10000 to 4000 where the hint reads the rest.
  - Read line numbers on every 5th line in the proxy [12]: risky for edits, needs an edit-task A/B.
  - `max_image_pixels` on by default [17]: measure on sessions with browser tools.
  - Cache lint for instruction files [16]: `prompts` flags volatile text early in the prefix.
  - Gemini `PreCompress` resume snapshot [14].
  - Deferred MCP tools in `mcp-proxy` [15]: one-line summaries plus a search tool, full schemas on demand.
  - Guide lines [17 each]: never restate tool output; delegate wide exploration to a subagent.
  - Context-size nudge at prompt time [17]: shipped (`contextnudge.go`, threshold 250k); its effect on cost is
    not measured yet: run `ab.sh` with the `compaction` experiment and `AB_CLAUDE_ENV`, compare cost with and without.
  - Exit codes in events [15]: lets `learn` and the hint see repeated failures.
  - Pasted logs, JSON and diffs in user prompts through the proxy pipeline [17].
  - Resume vs fresh session price in `gain` [17]; waste report per session in `replay` [17].
  - Instruction tiering in `prompts` [15]; session budget note [13]; test selection hint [14];
    headless task runner [14]; plugin hook pricing [16] (also covered by the settings audit task).

## Measured
- MCP tool description trimming (2026-11-01): `mcp_proxy.trim_descriptions` runs `terse.Prune` on descriptions
  only (names, schemas untouched; same text → same output, so the tool list stays cache-stable). Shipped off by
  default. Offline: on the 8-tool code-hosting fixture (`TestTrimDescriptions`, ratio 0.5) the list falls
  1501 → 1485 tokens (about 1%): terse drops only articles and hedges, and descriptions of real servers are
  mostly nouns and parameter docs, so the lever is small. The tool-choice A/B (`testdata/ab/`, needs the API
  and an MCP server task) has not been run, so the default stays 0; run it with a ratio of 0.3–0.5 before
  turning it on. A larger cut would need a description summarizer, which risks tool choice more.
- Replacing a Read result from the PostToolUse hook (2026-10-12, 456 Read results across all transcripts on one
  machine, 1.1 MB): allowed (the hooks docs: `updatedToolOutput` works for every tool, but for built-in tools it
  must match the tool's output shape or it is ignored). Read's shape is `{type: "text", file: {filePath,
  content, numLines, startLine, totalLines}}` and Claude Code numbers the lines itself, sequentially from
  `startLine`, so any change that removes a line misnumbers the result (the proxy keeps original numbers; a hook
  cannot). What stays safe is line-preserving: cutting lines over 300 characters to head and tail saves 0.44% of
  Read bytes; blanking comment-only lines would save about 6% but the agent would then copy edit anchors from
  text with holes in it, and Edit fails when `old_string` does not match the file. Not built: the reads are
  targeted (the agent asked for those lines). What is left is a size guard for whole-file reads of big files
  (deferred above: it can break Edit flows) and, with the LLM proxy on, its `renumber`d Read path.

- Subagents (`gascoigne context`, 2026-10-12, 90 days, one machine): 346 requests, about $6.5 of $485 (1.3%).
  Their hooks run like the main conversation's; there is little to gain from a guide line about them.
- Text added to conversations (`gascoigne context`, 2026-10-12, 30 days, one machine, $485): instruction files
  about $20 (4%), the skill listing about $9 (1.9%), agent listing $1.7, MCP instructions $1, a SessionStart plugin
  hook $0.6. Per-prompt hook context is named by event only. Nothing here is large: the lever is context size
  and cache rewrites, not these.

- Cache rewrites from transcripts (`gascoigne context`, 2026-10-12, 30 days, one machine, $485 at list prices with 1-hour cache writes priced
  as such): rewrites cost about $77 extra (16%): pauses over an hour $24, compactions $20, shrinking context
  $20, other changes within the cache lifetime $8, pauses of 5-60 minutes $5. Told apart further from
  the transcript: 9 requests where the context shrank slightly and nothing was read ($12: older content removed
  or rewritten, which looks like Claude Code's own context management; $20 of the above), 1 model switch, the rest unexplained.
  Requests above 400k tokens of context were 42% of the cost. Naming a system prompt or tool-set divergence needs
  request bodies: record the first differing part per proxied request in the LLM proxy (open idea). The report
  reads top-level usage, which advisor calls inflate (see "Cold-cache history share"); whether this data had any
  is unknown.

- Guide line "issue independent tool calls together in one turn" (2026-10-12, registration 3): added to the
  full guide without an A/B. Observation to make after two weeks of real use: requests per day per agent before and
  after (the dashboard and `gain` show requests and context per day; the LLM proxy has no session id, so use per-day request counts
  per agent). Drop the line if nothing moves.

- Marker audit with exact o200k counts (`internal/exact/`; Claude needs an API key, not yet measured):
  raw id 16→8 hex saves 7 tokens per hint (done); `(×60)`→`×60` and `[↑ …`→`[…` save 2 each but
  only ~0.1% of eval output; `… N lines omitted`, `§1`, `_cols/_rows`, `L12-30` have no cheaper
  form. Re-run with `tokens` and a key before changing Claude-facing markers.

- A/B on OpenRouter (`AB_ENV_FILE`, `~anthropic/claude-sonnet-latest`, 4 tasks × 3, "on" arm), 2026-10-11:
  base 12/12, $0.095/run, 484 output tokens; guide line "Keep your own text brief" 12/12,
  $0.091, 408 output tokens (−16%): kept. Instruction pruning (`prompts -terse 0.3` on CLAUDE.md
  and `.harness/*.md`) removes only 1.3–2.4% (the files hold few articles/fillers) and moved
  nothing (12/12, $0.093): no runtime use. Tasks are easy (all arms 100%); rerun on harder ones.

- Log repeat detection beyond the regex key (2026-11-02), both off by default. `optimizers.log.miner=drain`
  (Drain template miner, `internal/compress/drain`, `drain_max_vars: 2`, `drain_variants: 3`): out tokens
  log/app 1099→806, structured 809→526, mailer-base64 846→327, journalctl 3800→3427, no `keep:` fact lost, but
  lost artifacts rise slightly (app 593→599, dmesg 3→5, journalctl 13→14); without `drain_max_vars` free-text
  unit names merged and journalctl/dmesg lost facts. Next: decide on default after `gascoigne probe` on a real
  ledger. `rarity=true` (`max_lines/8` rarest entries over the cap): journalctl 3800→4696, dmesg 4172→5118
  (+24%) for no measured retention gain, since almost every line there is rare; filling the whole cap
  doubled the output. Only worth it on logs with mixed counts above `max_lines`; no fixture covers that yet.

- Log `bursts: true` (2026-11-02): across 427 fixtures one annotation (dmesg `(×33; mostly lines 661–687)`,
  +6 tokens), no measurable time (283→286 ms on 50k lines). `outliers: mad` changes no fixture. Template
  novelty needs no code: the first line of every template always stays. Whether the extra pointers help an
  agent is unmeasured (needs `ab.sh` on a burst task).

- Truncate `query_diverse: true` (maximal marginal relevance over the BM25 query matches, 2026-11-02): no
  change on any of 427 fixture or 88 ext cases (none cut a middle with repeated query matches); only a
  synthetic unit shows it (3 near-identical matches no longer hide the distinct one). Unproven on real output.

- Log `passes` (2026-11-02): default output unchanged on 427 fixture and 88 ext cases. Without `units`
  the journalctl fixture is smaller (out tokens 3800→3569, lost artifacts 13→12): the start/stop pairing
  may not pay once repeats are templated. Check on more journal/syslog output before dropping it.

- Gentle route (2026-11-02), forced on all 427 fixture cases with `-attr level=gentle`: out tokens 460875→603292
  (+31%, 81.0%→75.1% saved), 82 cases differ, fewer lost errors and artifacts where it cuts less (lsof errors
  98→30, journalctl artifacts 13→3, dmesg 3→0). Only the "… omitted" marker facts are gone, as intended. Whether
  an agent then stops fetching raw is unmeasured (needs real sessions or `ab.sh`). Found by it: with `context` 5 a
  slow batch folded into ×N (context lines left the outlier group and `dedupeRuns` merged them); fixed.

- Family-level gentle (2026-11-02): `history.family_rerequest_rate` 0.3 over 20 runs in 7 days, from
  `Stats` by `family_outcome`. Default on, but it only acts on a ledger with real re-fetch history; the eval
  uses a throwaway ledger, so no fixture shows it. Check the thresholds against your own ledger.

- Real-traffic replay (2026-11-02, `gascoigne replay -sessions 25 -set ...`: 25 newest Claude Code transcripts,
  964 requests, tool results 477595 raw → 455751 out, Bash 421431 out): `miner=drain` −767 tokens (−0.17%, Bash
  only); `outliers=mad`, `bursts`, `rarity`, `passes` minus units: no change; the whole `gentle` chain +383
  (+0.08%). Real tool results rarely hit the caps or repeat in words, so none of these moves much; the
  fixture gains (log/app 1099→806) come from long synthetic-shape logs. Keep drain off by default.

- Folding runs under 3 lines in the proxy (2026-12-04, `gascoigne replay`, built-in config, on the 25 newest
  non-subagent Claude Code transcripts idle for an hour: 1221 requests, 707057 raw tool-result tokens, the same
  files each run; `-set receivers.httpproxy.fold_min_lines=N`). N=3 (default): 690690 out, 44 results folded,
  message input $38.62. N=2: 687677 out (−3013, 0.43% of raw), 110 folded, $38.60. N=1: 684783 out (−5907,
  0.84%), 111 folded, $38.58 (−$0.04, 0.11%). N=0 (off): 696661 out, $38.70. No unstable messages in any run.
  The newest 25 idle files of any kind, as `-sessions 25` would pick them (12 are subagent transcripts, whose
  sidechain lines replay skips): 828 requests, 414174 raw; N=3/2/1 out 402762 / 400652 (−0.51%) / 398630
  (−1.00%), message input $31.95 / $31.93 / $31.91.
  Nearly all of the extra saving is boilerplate lines repeated across `Agent` async launch notices (5566 of the
  5907 tokens at N=1). Overlapping searches, the motive, gain little: Bash −219 (0.03%) at N=2 and −341 (0.05%)
  at N=1, no other tool changed. Not under the 0.5% drop threshold at N=1, so not listed as dropped; the default stays 3.
  Retry as a narrow change for the launch notices rather than a lower `fold_min_lines` for every tool; whether
  an agent is hurt by pointers in place of those lines or of single lines is unmeasured.

- The 10-19 token band under the 20-token hint floor (`minSaving`, 2026-12-04, read-only copy of one real
  ledger, 15.5 days from 2026-11-18, 20671 events). The event columns cannot show it (a rejected run records
  out = in), but the reason `saved N tokens (in → out) < 20, …` keeps the would-be figures. It exists only for
  runs under the floor: 1029 events, of which 237 would have grown, 72 saved 0, 410 saved 1-9 and 310 saved
  10-19 (258 `exec`, 43 `hook`, 9 `cli`), 4476 tokens in all. The hint cost is not stored: `tokens.Estimate` of
  `[raw:<id>]` averages 8.7 tokens over the ledger's 4128 stored ids, 9.7 with its line break. Net of that the
  band is worth about 1450-1760 tokens, or 2800-3400 per 30 days: 0.05-0.06% of the 2.88M tokens optimized runs
  saved in the window. At the dollar rate of the short-run fold replay above (roughly $7-13 per million
  tool-result tokens, a different sample) that is under $0.05 a month, far below the $0.7 of the hint wording
  entry. Not counted: re-fetches of newly shortened output (they lower the gain), and for line-numbered proxy
  Reads the numbers restored on kept lines only (the real saving is at least the one recorded, so some events
  belong higher). The margin to $0.7 is wide. All of the window postdates the short hint (`87f4089`). No code
  change; `minSaving` stays 20. Retry if a ledger shows the band many times larger.

- Crushing embedded single JSON objects (2026-12-04, `embedjsonoptimizer`): besides `records` spans, a
  top-level embedded object was crushed when its compact form minus the render saved 20 tokens or more,
  whole-line objects skipped. Fixtures stayed at 2425297 -> 463778 tokens (80.9%), 0 cases changed, so it was
  reverted under the 0.2 point stop rule. No record-free object in the build, doc, log, test or task fixture
  directories cleared 20 tokens, and no real in-scope capture was found. Retry only with a real capture
  holding a large embedded object with long strings, hashes or empty fields that can move the total.

- Cold-cache history share (2026-12-04, one machine, last 30 days, read-only over Claude Code transcripts, no API
  calls; 653 transcript files, 645 with requests: 118 main with 9172 requests at a mostly 1-hour TTL, 527
  `subagents/` files with 12886 requests at a mostly 5-minute TTL; $991 at list prices, $153 of it advisor calls).
  Method: requests deduped by message id; a miss is `rewrites()`'s rule (read short of the previous context by
  max(2000, 5%)); a TTL miss is a miss after a gap, from send to send, longer than the TTL of the last cache
  write; compaction is a `compact_boundary` or `rewrites()`'s context drop. Context is rebuilt from the file up
  to each request (reset at a boundary, preserved messages kept). Foldable = all earlier `tool_use` inputs plus
  tool results already sent once, at 3.14 characters per o200k token times the model's factor in `internal/cost`
  (all message text so estimated is 0.94 of main and 0.96 of subagent context above each file's smallest).
  - TTL misses: main 33 requests (0.36%, 22 files), share of context weighted by size 45% (`tool_use` 20%, old
    results 25%; per file p10/50/90 15/36/58%). Subagents 21 (0.17%, 15 files), 71% (16% and 55%; per file
    35/60/79%). Counting the newest results too changes either by under 0.2 points. The other 608 files with
    requests have no TTL miss.
  - Compaction: main 11 requests counted (18 boundaries in the files), subagents none; foldable share 0 (little
    besides the summary survives).
  - Rewrite cost (written again at write minus read price, capped at the request's context): main $21.7 (6.6%:
    TTL $16.6, compaction $2.7, other misses $2.4), subagents $26.2 (4.0%, all TTL). Share x rewrite cost, per
    request: main $7.6 (2.3%), subagents $19.7 (3.0%), together $27 (2.8%).
  - That is not the whole bound: folded blocks must stay folded, which also saves their cache writes in full and
    their later reads. Upper bound with every foldable block removed whole at TTL and compaction misses, until the
    next compaction or the end of the file: main $23.5 (7.1%: $9.0 at the cold request, $13.4 later, $1.1 advisor
    input), subagents $28.3 (4.3%: $20.4, $5.4, $2.5), together $52 a month (5.2%). Folding at the 3 other main
    misses too: $56 (5.6%). A real fold keeps stubs and recent results, so it saves less.
  - Advisor calls distort `gascoigne context`: their requests report top-level usage summed over two `message`
    entries of `usage.iterations`, about twice the context, so the next request looks like a compaction. Reading
    top-level usage, this script found 17% rewrite cost on the same files ($146 of $838, advisor calls not
    priced) against $48 corrected. Unknown: how much of the 2026-10-12 figure (16%)
    this explains (no transcripts from then remain).
  - Limits: transcripts, not wire bodies (21 subagent requests held more foldable text than their context and
    were capped at 100%, so something was cleared before sending); thinking and 339 images not counted; the
    summarizing request of a compaction is not seen; 5 subagent requests read the cache despite a gap over the
    TTL, where a proxy going by time alone would bust it (not subtracted). Codex and other agents unmeasured. Main
    conversations had 325 gaps over 5 minutes (3.6% of requests); their cost at a 5-minute TTL was not simulated.
  - Not built. Before a build: the proxy has no session id; a result shrunk on a cold request must stay
    byte-identical on every warm request after it; an in-memory LRU does not guarantee that across a restart.
    Retry with `replay` on the transcripts with TTL misses, with a real fold in place of whole removal.

- Folding whitespace-only diff hunks (2026-12-04, design pass over `git log -p` of this repo, 617 commits,
  10513 hunks; not implemented). One hunk was truly whitespace-only (a gofmt realignment), about 80 tokens or
  0.003 points of the fixtures suite against the 0.2 point stop rule. Comparing a whole hunk with whitespace
  removed matched 7 hunks, 6 of them real changes (line moves, a reorder, a string literal, blank-line
  deletions). Retry only with a capture where whole-hunk re-indents of a brace language are common, with a
  line-by-line rule and a file type allowlist.

## Tried and dropped
Measured; don't retry without new data.
- Truncate budget 5000 instead of 10000 (2026-11-18): `gascoigne replay -sessions 25` with
  `optimizers.truncate.max_tokens=5000`, `head_tokens=1600`, `tail_tokens=1600` saved 237 of 66951 Bash
  tokens (0.4%), the same 237 as the default budget (66280 raw); message input cost $3.58 → $3.55 against
  $3.57 → $3.54. The 25 newest sessions hold almost no output above 4000 tokens, so the replay cannot show the
  estimated 100-200k per 7 weeks, and its throwaway ledger reports no rerequests. Retry with a replay over
  sessions that hold big outputs, or from live-ledger `Ledger.Impact` rerequest counts.
- Rerun nudge in the hint (2026-10-12): `learn` finds no `rerun` habit on a month of one real ledger (two
  session/command pairs with three or more shortened runs, none by `learn`'s rule), and the `rerun` optimizer
  already folds the repeated lines. Retry if `learn` shows the habit on other ledgers.
- Generic multi-line repeat folding: the log engine already folds repeated traces; after the
  engines +1.6 points on a repeated-trace fixture, before them it broke test/task/log goldens.
- Replacing stale/superseded file reads in the proxy: reads are ~4% of context and the 1h
  prompt-cache TTL leaves ~0.2% of requests cold, so rewriting on a cold cache saves ~0.2% of
  input cost; on warm requests it busts the cache. Unedited re-reads are ~0 (proxy fold covers
  them). Re-measured 2026-12-04 on 5-minute-TTL Claude Code subagents (see "Cold-cache history share");
  codex is still unmeasured.
- Model-based rewriting of prior reasoning: nondeterministic or lossy; signed thinking blocks
  cannot change. (Extractive prose compression with a local model is the opt-in `prose` optimizer:
  lossy, original kept in the ledger, off in the default chain and the eval.)
- Trimming edit-tool result echoes in the proxy: Claude Code Edit/Write results average ~165 bytes
  (a one-line confirmation), 1.7% + 1.0% of tool-result bytes over 40 sessions; nothing to trim.
- Folding repeated reminders in the proxy: transcripts hold few `<system-reminder>`s; repeats
  are per-prompt hook context (34.6 KB over 40 sessions, ~330 tokens per session vs ~25k tokens
  of instructions per request), mostly prompt-cache reads, and repeating is what those hooks want.
- SIMD JSON parsing: decode is ~30% of jsonx time (35–70 MB/s) and Go values must still be
  built; revisit only if decode dominates real workloads.

- Guide line "to count or aggregate across many files, write a short script and print only the
  result" (2026-10-12, OpenRouter `~anthropic/claude-sonnet-latest`, tasks `count-optimizer-tests`
  and `count-lazyre-files`, 3 repeats each, "on" arm): 6/6 pass with and without the line. Warm-cache
  runs cost the same ($0.027 / $0.046 per task, 2-3 turns); the mean gap ($0.105 vs $0.069) is one
  cold-cache first run in the base arm. Agents already answer these with one shell command.
  Retry on tasks that need reading dozens of files by hand.

- Proxy `shape_output` (a "be terse" note ending the Anthropic system prompt, 2026-10-12, OpenRouter, 4
  tasks × 3, brevity line of the guide in both arms): 12/12 pass each; output 502 → 423 tokens (−16%)
  but mixed per task and noisy. Dropped: the guide's SessionStart line already asks for brevity (also
  measured, −16%), and editing the system prompt in the proxy touches what the API and the login terms
  treat as the client's own; session-start context does not. `ab.sh` keeps `AB_HTTPPROXY` for other
  proxy settings.

- Adaptive MCP learning (2026-10-29): derive `skip`/`lazy` rules from observed use (a tool whose results are
  always re-fetched raw, a tool never called) and propose them on the review page. Not done: the review
  only judges and the user decides; "Learn now" and `mcp_proxy.rules` cover the manual path. Per-rule
  optimizer chains (`optimizers: [...]` on a rule) were also left out: nothing needs them yet, and a
  chain per tool breaks the one deterministic `router.default` the eval measures.
- Rewriting history in the LLM proxy (2026-11-01): on one real ledger cache writes were 1.5% of reads; any
  byte change in the prefix turns a cheap read into a write for everything after it. Only a cold-cache
  variant is sane.
- Lowering `minsize` (2026-11-01): bypassed commands sum to about 450k tokens a month at 50-70 tokens each;
  the 20-token hint floor (`pipeline.go`) eats most of any saving.
- PreToolUse deny on big Reads (2026-11-01): a deny costs a turn and can break Edit flows. A data-file type
  guard (`.lock`, `.jsonl`, `.min.js`, `.map`, `.ipynb`) is the only shape worth an A/B.
- Shortening the hint wording (2026-11-01): about $0.7 a month on one ledger; reconsider after per-family
  Claude token factors price it (task 013).
- Identical Read fold in the hook (2026-11-01, built then reverted): the 26% "byte-identical re-reads" figure
  counted `api-request-blob` transcript entries, which copy earlier requests and so repeat every result. On
  `user`/`assistant` entries only, 1632 Reads in 30 days had 138 repeat paths, 65 of them with changed text,
  and none identical. Claude Code already answers an unchanged re-read itself. Retry only with a count that
  skips `api-request-blob` entries. Other figures taken from transcripts the same way (`raw` full vs partial
  calls, image counts) may be inflated too.
