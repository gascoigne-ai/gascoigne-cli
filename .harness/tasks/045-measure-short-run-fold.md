status: todo
kind: chore
commit: docs(harness): record short-run fold replay
scope: .harness/backlog.md
depends_on:

# Measure folding of runs under 3 lines

The proxy folds verbatim runs of at least `fold_min_lines: 3` lines across tool results. Overlapping searches may leave runs of 1-2 lines. This is not the dropped generic multi-line repeat folding (`backlog.md:188-189`, in-pipeline, one output); it is the proxy's cross-result fold.

The real limit is pointer cost: a pointer costs about one match line, `match` requires the run to be bigger than its pointer (`receiver/httpproxyreceiver/fold.go:102`), and `save` requires 40 tokens (`fold.go:211`). A pointer that replaces search matches also hides which lines matched.

## Do
Run `gascoigne replay -sessions 25` at the default, then with `fold_min_lines` 2 and 1 (exact key: `bin/gascoigne help replay`). Record tokens and cost under Measured in `.harness/backlog.md`. Under 0.5% of tool-result tokens: move the idea to Tried and dropped.

No code. Skip `make check` (docs only) and say so.
