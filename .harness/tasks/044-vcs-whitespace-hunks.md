status: todo
kind: feature
commit: feat(vcs): fold whitespace-only diff hunks
scope: internal/compress/**,optimizer/**,testdata/eval/vcs/**,.harness/architecture/families.md
depends_on: 043-embedjson-single-object

# Collapse whitespace-only diff hunks

Candidate. A hunk whose `-` and `+` lines are equal after removing whitespace becomes one marker line with the hunk header. This drops whole text lines; it is not whitespace trimming.

## Test first
- An eval case from a real `git diff` of this repo that holds a re-indent hunk beside a real change; the real change is a `keep` fact.
- Table test: a Python diff stays untouched (indentation is meaning).

## Stop rule
Gain under 0.2 points or a lost `keep` fact: revert and record under Measured in `.harness/backlog.md`.

## Docs
`.harness/architecture/families.md` vcs row.

## Verify
`make check`, `make eval`.

Model: unchanged
