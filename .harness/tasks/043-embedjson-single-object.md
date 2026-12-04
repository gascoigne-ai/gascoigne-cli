status: todo
kind: feature
commit: feat(embedjson): crush embedded objects that shrink
scope: optimizer/embedjsonoptimizer/**,testdata/eval/**,.harness/architecture/families.md
depends_on: 042-jsonx-map-table-flatten

# Crush embedded single JSON objects

Candidate. `value()` (`optimizer/embedjsonoptimizer/embedjson.go:73-87`) requires `records()`, so a large embedded object with long strings, hashes and empty fields stays as written. Whole-document JSON is already rendered compact.

Whitespace alone is not the case (`.harness/recommendations.md`): the gain must come from the crusher's `drop_empty`, `max_string` and `shorten_hashes`.

Scope: replace the `records` gate with "render saves at least N tokens" (N a named constant, start at 20). Keep `records` spans as they are.

## Test first
- An eval case from real captured output (a log or test failure with an embedded object) with `keep` facts.
- Unit test: the object span shrinks, a small object stays.

## Stop rule
Fixtures total gain under 0.2 points, or any lost `keep` fact: revert and record the result under Measured in `.harness/backlog.md`.

## Docs
`.harness/architecture/families.md:98`.

## Verify
`make check`, `make eval`.

Model: unchanged
