status: todo
kind: bug
commit: fix(test): keep tests off the real XDG_DATA_HOME
scope: cmd/gascoigne/**
depends_on:

# Tests sandbox XDG_DATA_HOME

Score 5 x 6 = 30, fix. `extension/ledger/config.go:93` reads `XDG_DATA_HOME` for the default ledger path. `sandbox(t)` (`cmd/gascoigne/unwrap_test.go:12-18`), `TestMain` (`cmd/gascoigne/main_test.go:32-34`) and `TestMainKeepsTestsOffRealHome` (`main_test.go:15`) redirect HOME, XDG_CONFIG_HOME, XDG_CACHE_HOME and XDG_STATE_HOME but not XDG_DATA_HOME. A developer who sets it gets test events in the real ledger, and `make check` fails on a read-only data dir (`hook_subagent_test.go:95`).

Leave `uninstall_test.go:17,54`: it sets the variable to `""` on purpose.

## Test first
- Add `XDG_DATA_HOME` to the name list of `TestMainKeepsTestsOffRealHome`; it fails whether the variable is set or unset (`""` has no temp prefix).
- New `TestSandboxRedirectsDataHome`: after `sandbox(t)` the variable is under the returned home. Comment above it says what went wrong.

Then add the variable to `sandbox(t)` and `TestMain`.

## Verify
`make check` with a temp HOME and XDG dirs. Then `XDG_DATA_HOME=<empty temp dir> make check`: the dir must hold no `gascoigne/ledger.db`. If one appears, another package opens the default ledger: report it, do not widen the scope.

Model: unchanged
