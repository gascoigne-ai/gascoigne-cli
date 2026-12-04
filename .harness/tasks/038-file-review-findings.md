status: todo
kind: docs
commit: docs(harness): file the 2026-12 review findings
scope: .harness/backlog.md
depends_on:

# File the review findings below the fix threshold

Add a "Code review audit (2026-12-03)" block under Open in `.harness/backlog.md`. Each entry: finding, score (frequency x impact), why it is not fixed now, and the signal to retry. No code changes. Skip `make check` (docs only) and say so in the report.

Entries:
- **Sync note lost on UserPromptSubmit** (`cmd/gascoigne/hook.go:66-67`), 2 x 2 = 4. Sync and `checkReleaseQuick` on prompt are intended (`architecture/hooks.md:32-38`); only the wording is dropped. Do not skip `sessionNotes`: that removes the autosync. If fixed later, add the note to `promptHook`'s `additionalContext`.
- **Shell branch of `optimizeHook` lacks the blank and `hint.Re` guard** (`hook.go:186-190` vs `posthook.go:176`), 2 x 2 = 4. Codex only; needs shell output that holds a stray `[raw:id]`. A blank-text test passes today; only a hinted-text test fails.
- **Fold "orphan" raw row** (`receiver/httpproxyreceiver/fold.go:214-221`): not a bug, 3 x 1 = 3. The row backs the fold event (`RawID`, `saveOutput`) that the dashboard and `probe` read. Reusing the earlier id would not work: `saveOutput` keeps the first output.
- **`time.Now()` in `SaveRaw` (195, 208) and `MarkFailure` (374)** (`extension/ledger/ledger.go`), 1 x 2 = 2. `l.now` differs from `time.Now` only in tests. Fold into the next task that needs a fake clock on `raw`. The gzip `Close` change is a no-op: `io.ReadAll` reaches EOF, where the CRC is already checked.
- **`values[0]` in `embedjson.value`** (`optimizer/embedjsonoptimizer/embedjson.go:75`), 1 x 3 = 3. Unreachable: `Spans` returns only valid `{` or `[` values.
- **Transcript tail read twice per hook** (`hook.go:76`, `adoptEvent` -> `transcriptModel`), under 1. One extra 256 KB page-cache read. Fix only with a benchmark showing over 1 ms per hook.
- **`holds` unpacks the stored payload on every duplicate save** (`ledger.go:215-230`). Unmeasured. A `sum` column changes the persisted format: USER DECISION. First add a duplicate-save benchmark to `SUITES=ledger make eval`.
- **Fold computed when `ledger == nil`** (`results.go:34`, `fold.go:186`), 1 x 1 = 1. If ever done: `touch = !skip && r.ledger != nil`, so state is still remembered.
- **OpenAI and Gemini images in `shrinkImages`**: a feature. Needs real captured requests as fixtures. USER DECISION.
- **Schema dedupe**: description trimming gave 1% (`backlog.md:90-96`); the bigger lever is deferred tools (`backlog.md:79`). Retry after counting repeated subschemas on real tool sets, then `SUITES=mcp make eval`.
- **Import-block fold in `catoptimizer`**: adding an import is a common edit and text with holes breaks Edit anchors (`backlog.md:101-106`, `backlog.md:75`). Needs a paid edit-task A/B. USER DECISION.
- **PNG metadata strip**: rejected. Image tokens are pixels / 750 (`architecture/llm-proxy.md:71-73`); bytes cost nothing, and downscaled images are re-encoded already.
- **Token-budget MCP mode**: `max_tools` already caps the list (`configs/default.yaml:12`, `architecture/mcp.md:49`); `decisions.md:128` rejects a knob per threshold. Retry with the deferred-tools A/B.

Acceptance: block present, line refs checked against the files, no code touched.
