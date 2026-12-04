status: todo
kind: bug
commit: fix(httpproxy): skill fences close only on a matching fence
scope: receiver/httpproxyreceiver/skills.go,receiver/httpproxyreceiver/skills_test.go,.harness/architecture/llm-proxy.md
depends_on: 039-test-sandbox-xdg-data-home

# Skill code fences nest by CommonMark rules

Score 2 x 3 = 6, fix. `shrinkSkillText` (`receiver/httpproxyreceiver/skills.go:126`) closes a fence on any line that starts with `t[:3]`, so an inner fence closes a longer outer one and later prose is folded as code. Recoverable through raw.

Rule: the opener gives the fence char and run length; a closer is the same char, a run at least as long, with nothing after it but spaces. An unclosed fence still runs to the end (pin that first).

## Test first
Table test `TestShrinkSkillTextNestedFences`, comment above it says what went wrong:
- four-backtick outer block with a three-backtick inner block, body over max: one pointer for the outer body, prose after the outer closer byte-exact;
- a three-backtick line with an info string (`go`) inside a three-backtick block is not a closer;
- `~~~` does not close a backtick fence.

## Docs
`.harness/architecture/llm-proxy.md` Skills bullet (65-70).

## Verify
`make check`.

Model: unchanged
