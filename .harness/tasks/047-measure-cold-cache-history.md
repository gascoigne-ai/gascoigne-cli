status: blocked
kind: chore
commit: docs(harness): record cold-cache history share
scope: .harness/backlog.md
depends_on:

# Size the cold-cache history diet

Not rejected: `backlog.md:224-226` drops warm-cache rewriting and says only a cold-cache variant is sane; `backlog.md:71-73` holds it open. Idea: on a request that follows a cache TTL gap or a client compaction, fold old assistant `tool_use` inputs (Write and Edit bodies) that a later result supersedes.

For: cache rewrites cost about 16% (`backlog.md:115-117`). Against: `backlog.md:190-193` (about 0.2% of requests are cold at the 1h TTL; re-measure for 5-minute agents).

Design costs to state before any build: the proxy has no session id (`backlog.md:125`), and a result shrunk on a cold request must stay byte-identical on every warm request after it, which the in-memory LRU does not guarantee across a restart.

## Do
Per transcript, measure the share of context held by `tool_use` inputs and old results on requests after a TTL gap or compaction. Upper bound = that share x rewrite cost. Record under Measured in `.harness/backlog.md`.

Blocked: needs USER APPROVAL (reopens a dropped direction, may cost API money).
