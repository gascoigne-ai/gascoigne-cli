status: todo
kind: feature
commit: refactor(component): split the Ledger port
scope: component/**,extension/ledger/**,internal/service/**,internal/mcptool/**,filter/historyfilter/**,cmd/gascoigne/**,inproc/**,.harness/architecture/**,receiver/mcpreceiver/mcp_test.go
depends_on: 033-unexport-unused-api

# Split the 6-method Ledger port

`component/ledger.go:133` `Ledger` has 6 methods (guideline: about five). Three more capabilities are found by type assertion (`UsageRecorder`, `OutputHistory`, `ToolStatRecorder`). 14 interfaces overall vs the 6-port guideline.

First run the `data-model` audit skill and report; change nothing until the user agrees. Then split into `RawStore` (`SaveRaw`, `GetRaw`), `Recorder` (`Record`, `MarkFailure`, `Failures`), `StatsSource`, type `Stat.Outcome` as `Outcome` (`component/ledger.go:76`), and add `Grouping` and `FailureReason` types for `StatsQuery.By` and `MarkFailure`.

CORE CONTRACT CHANGE: needs explicit user approval. Persisted ledger format and its version stay unchanged, or get a migration plus fixture.

## Model
Write the design note: access pattern per caller (receivers write, reports read, retrieve reads raw), the structures chosen, the rejected single wide port, and the signal to revisit.

Acceptance: `make check`, `make eval`, `SUITES=ledger make eval`.

Core change approved 2026-12-04. The audit report still goes to the user before any change.

## Decided after the audit (2026-12-04), replaces the three-way split above
Add `Stat.Outcome Outcome`, `type Grouping string` with typed `By*` constants for `StatsQuery.By`, and
`type FailureReason string` with typed constants for `MarkFailure` and `FailureInfo.Reason` (an open set:
`gascoigne fail -reason` takes free text, no validation). Extract `StatsSource{Stats}` and narrow the
report functions in `internal/mcptool` to it. `Ledger` stays one composite. Persisted and JSON formats
stay unchanged.
