status: todo
kind: chore
commit: docs(harness): record the minSaving band size
scope: .harness/backlog.md
depends_on:

# Size the 10-19 token savings band

Question from the review: is `minSaving` (20, `internal/service/pipeline.go:162`) evaluated before the proxy's `renumber` (`receiver/httpproxyreceiver/results.go:116`) and fold? Answer: not a bug. The floor compares the number-stripped text; `renumber` restores numbers on kept lines only, so the real saving is at least the measured one. The floor errs toward keeping the original. Score 2 x 1 = 2.

A reason to look anyway: the hint is now `[raw:<8 hex>]` (`decisions.md:79-82`, `backlog.md:128-129`), under 20 tokens, so 20 may be high. Against it: `backlog.md:227-228` and `backlog.md:231-232`.

## Do
On a real ledger, count events whose reason starts `saved` and sum `in - out - hint cost` for savings of 10-19 tokens. Record under Measured in `.harness/backlog.md`.

Any code change is core (`internal/service`): needs USER APPROVAL, and only if the band is worth more than the hint-wording figure (`backlog.md:231`).

No code. Skip `make check` (docs only) and say so.
