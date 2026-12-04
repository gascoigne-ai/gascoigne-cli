status: todo
kind: feature
commit: feat(jsonx): map tables flatten nested values
scope: internal/compress/jsonx/**,testdata/eval/**,.harness/architecture/families.md
depends_on:

# Map tables flatten nested values and never grow

Experiment, not a bug. `tabulateMap` (`internal/compress/jsonx/table.go:74-100`) has no flatten attempt and no size check; `table` (21-39) has both.

Scope: try the plain and the `Flatten`ed object values, keep the smaller, and return the object unchanged when the table is not smaller.

Not in scope: the `LosslessMinSaving` gate (it would un-tabulate maps that save under 30% today, so savings regress) and the `sample.Sample` fallback (lossy on lockfile `packages`: user decision).

## Test first
- `TestTabulateMapFlattensNested`: dotted columns are chosen when smaller.
- `TestTabulateMapKeepsObjectWhenTableIsLarger`. If no input makes it fail, drop the gate and say so in the report.

## Docs
`.harness/architecture/families.md` data row (19).

## Verify
`make check`, `make eval` (savings must not regress, `raw ok` never `NO`). Fixtures use real tool output.

Model: unchanged
