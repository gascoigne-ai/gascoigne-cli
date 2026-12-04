status: todo
kind: bug
commit: fix(httpproxy): image events name the agent and model
scope: receiver/httpproxyreceiver/**,.harness/architecture/llm-proxy.md
depends_on: 040-skill-fence-nesting

# Image events carry agent and model

Score 6 x 2 = 12, fix. `keepImage` (`receiver/httpproxyreceiver/images.go:17`) records a `component.Event` with no Agent or Model, so image savings drop out of per-agent and per-model reports.

Scope: `shrinkImages(ctx, block)` (`formats.go:230`) and `keepImage` take `info meta`; the call site `shortenBlock` (`formats.go:73`) already has it. No provider work (OpenAI and Gemini shapes are filed in 038).

## Test first
`TestImageEventNamesAgentAndModel`: a request with a User-Agent and a model, a fake ledger, an image above `max_image_pixels`; the recorded event has Agent and Model set. Comment above it says what went wrong.

## Docs
`.harness/architecture/llm-proxy.md` Images bullet (71-73).

## Verify
`make check`.

Model: unchanged
