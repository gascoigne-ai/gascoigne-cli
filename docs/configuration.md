# Configuration

The built-in config (`configs/default.yaml`, embedded in the binary) holds every default.
Your config file is laid over it, so it only needs what you change. Change settings per run
with flags, per agent with environment variables, or for good in your file.

## Your config file

On first run gascoigne writes `$XDG_CONFIG_HOME/gascoigne/config.yaml` (usually
`~/.config/gascoigne/config.yaml`) and says so once on stderr. It lists **every setting of
every component, commented out**, with a short note on each, so the defaults apply until you
change something:

```yaml
## One engine per family. Limits keep what an agent acts on first and mark every gap.
# optimizers:
#   grep:
#     max_per_file: 15                            ## distinct match lines per file
```

### After an upgrade

New versions add, rename and drop settings. Your file only holds what you changed, so new
defaults apply on their own; the template part is what goes stale.

- **A file that sets nothing** is refreshed by itself on the next command (the old one is kept
  as `config.yaml.bak`), so new settings show up in it.
- **A file with settings** is left alone, unless it names a setting that has been renamed: then
  the next command rewrites it on the new template with your settings, and keeps the old one as
  `config.yaml.bak`. Restore that file to go back to an older gascoigne. A symlinked file, or one
  with a setting this version does not know, is not rewritten. `gascoigne config -upgrade`
  rewrites on request, dropping the settings this version no longer has and naming each.
- **A setting this version does not know** stops every command with an error naming it and
  pointing at `config -upgrade`, instead of being ignored.
- **The `version` key** (`version: 1`, at the top of the template) names the config format. A file
  without it is version 1, so older files keep loading, and `config -upgrade` writes it. It is not a
  setting: a file with only `version` still counts as one that sets nothing. A version newer than
  this gascoigne supports (also in `.gascoigne.yaml`) stops the command with an error naming the
  file; `config -upgrade` refuses it too and leaves the file alone. Update gascoigne instead.


To change a setting, uncomment it together with its parent keys:

```yaml
optimizers:
  grep:
    max_per_file: 40
```

An existing file is never overwritten. Delete it to get a fresh template.

## Where config comes from

The built-in defaults, with the first file found laid over them:

1. `-config path`
2. `$GASCOIGNE_CONFIG`
3. `$XDG_CONFIG_HOME/gascoigne/config.yaml` (created on first run when neither of the above is set)

Layering rules: maps merge key by key; a value or a list you set replaces the default one
(to add a header to `web.http.drop_headers`, list them all); a key left empty, such as a parent
uncommented without children, keeps the default. Decoding is strict: an unknown field is an
error, so typos fail loudly.

```sh
gascoigne config                                  # print the effective config
gascoigne config -set optimizers.log.max_lines=100
```

### Old web optimizer ids

The optimizers `html`, `http`, `aria` and `websearch` are now one optimizer, `web`, with the keys
`html`, `http`, `aria` and `search`. Old files keep loading: `optimizers.html.links` reads as
`optimizers.web.html.links`, a named instance `html/strict` as `web/strict`, and the old ids in router
and pipeline lists, `-only`, `-disable` and `-set optimizers.…` paths as `web`. `gascoigne config
-upgrade` rewrites your file and names each rename.

- Disabling or listing any one old id acts on the whole web optimizer.
- One list cannot name two web instances (such as `[html/strict, aria]`): put the settings in one
  `optimizers.web/<name>` and list that. One file cannot set the same settings under the old and the new id.
- Ids inside a `-set` value are not rewritten: write `-set 'router.default=[web,doc]'`.

## Per-run overrides

| Flag | Environment | Effect |
|---|---|---|
| `-set path=yaml` (repeatable) | `GASCOIGNE_SET` (`;`-separated, applied before flags) | Assign any value by path. |
| `-only a,b` | `GASCOIGNE_ONLY` | Keep only these optimizers in every chain. |
| `-disable a,b` | `GASCOIGNE_DISABLE` | Drop these optimizers from every chain. |

```sh
gascoigne exec -set optimizers.grep.max_per_file=50 -- rg TODO
gascoigne exec -set 'router.default=[git,grep]' -- git log
GASCOIGNE_SET='optimizers.doc.max_tokens=8000;optimizers.log.context=4' gascoigne wrap claude
GASCOIGNE_DISABLE=cat gascoigne wrap codex
```

Values are YAML, so lists and maps work: `-set 'optimizers.doc.man_drop=[SEE ALSO,BUGS]'`.

Per payload, `-attr k=v` sets attributes optimizers read:

| Attribute | Effect |
|---|---|
| `cmd`, `file`, `url`, `mime` | Detection hints (normally set by `exec`, `fetch`, `compress`). |
| `query` | What you are looking for; steers sampling and page sections. |
| `raw=true` | Bypass optimization. |
| `cat_mode=full\|clean\|outline` | Source file mode for this payload. |
| `hint=top` | Print the retrieve hint before the text (used before `| head`). |

## File structure

```yaml
extensions:   { <type>: {…} }          # shared services (the ledger)
receivers:    { <type>: {…} }          # where input comes from
filters:      { <type>: {…} }          # continue or bypass, tag content types
router:
  default: [<optimizer>, …]            # chain when no route matches
  routes:  [ … ]                       # optional overrides per command/content
optimizers:   { <type>: {…} }          # one entry per optimizer used
exporters:    { <type>: {…} }          # where results go
experimental: [ … ]                    # not stable yet: prompts, learn, continuity, or all (gascoigne setup -experimental turns them on too)
pipelines:
  <name>:
    receivers: [ … ]
    filters:   [ … ]
    exporters: [ … ]
    optimizers: [ … ]                  # the optimizers active in this pipeline (empty: every one the router names)
    router:    { … }                   # optional, overrides the top-level router
```

Component ids are `type` or `type/name` (two differently configured instances of one type).

### Built-in pipelines

| Pipeline | Used by | Receivers → exporters |
|---|---|---|
| `cli` | `gascoigne run` | stdin → stdout |
| `exec` | `gascoigne exec` | exec → stdout |
| `hook` | `gascoigne hook codex` | hook → (result back to the agent) |
| `mcp` | `gascoigne mcp` | mcp → (tool results) |
| `mcp-proxy` | `gascoigne mcp-proxy` | mcp_proxy → (tool results) |

All use the filters `bypass, detect, minsize, history`. Each lists its active optimizers under `optimizers:` in `configs/default.yaml`, today the same chain everywhere; trim a list to turn an optimizer off for one pipeline (e.g. `-set pipelines.mcp.optimizers=[json,log]`). A router entry a pipeline does not list never runs there.

### Routing

Optimizers select the blocks whose detected type they understand, so one default chain
serves every input:

```yaml
router:
  default: [task, test, build, git, grep, ls, json, data, log, cat, pkg, table, db, k8s, cloud, infra, web, doc]
```

Order matters only where engines hand off: `web` turns pages into markdown, then `doc`
shrinks the markdown; `task` composes test/build/pkg sections before they are seen alone.
Routes are for exceptions. The first matching route picks the chain:

```yaml
router:
  routes:
    - name: big-logs
      match: { content: "log/*", min_tokens: 2000 }   # glob over block types; any block matches
      optimizers: [log]
    - name: terraform-raw
      match: { attrs: { cmd: "terraform plan*" } }     # globs over payload attributes
      optimizers: []                                    # leave the output as it is
  default: [task, test, build, git, …]
```

`match` also takes `kind` (`cmd_output`, `tool_result`, `message`, `json`). The chosen route
is recorded per event, so `gain -by route` shows what each one did.

Routes you add replace the `routes` list as a whole, like any list.

## Component options

### Extensions

| Option | Default | Meaning |
|---|---|---|
| `ledger.path` | `$XDG_DATA_HOME/gascoigne/ledger.db` | sqlite database; env vars are expanded. `GASCOIGNE_LEDGER` overrides it. |
| `ledger.memory` | `false` | `true` keeps the ledger in this process: no file, everything gone at exit. For embedders such as the SDK; the same as `path: ":memory:"`, and it wins over `GASCOIGNE_LEDGER`. |
| `ledger.memory_max_bytes` | `67108864` | Memory mode only: cap on stored originals (gzip size, 64 MiB). The oldest are dropped first. |
| `ledger.raw_ttl` | `720h` | How long originals stay retrievable (30 days). `0` keeps them forever. |
| `ledger.events_ttl` | `8760h` | How long runs and their steps, API usage and failure history stay (a year). `0` keeps them forever. |
| `ledger.recover_after` | `3` | Optimized runs of a source in a row, with no new raw fetch of its original, that forgive one of its failures, taking it back from the gentle route toward normal. `0` keeps failures until `events_ttl` or `gascoigne forget`. |
| `ledger.rollup_ttl` | `0s` | How long the daily totals of runs pruned at `events_ttl` stay (per day, agent, model, command, route, outcome and optimizer), so `gain` keeps its history. `0` keeps them forever. |
| `ledger.stats_ttl` | `8760h` | How long the daily per-tool MCP stats (definition size and calls per server and tool) stay (a year). `0` keeps them forever. |

### Receivers

| Option | Default | Meaning |
|---|---|---|
| `stdin.kind`, `exec.kind`, `hook.kind` | `cmd_output` | Payload kind of the input block. |
| `mcp.fetch_timeout` | `20s` | Time limit for one `fetch`. |
| `mcp.fetch_max_bytes` | `5242880` | Response bytes read by `fetch`. |
| `mcp.retrieve` | `retrieve` | Name of the tool returning originals. |
| `mcp_proxy.command` | — | Downstream server command; the CLI passes it after `--` instead. |
| `mcp_proxy.retrieve` | `gascoigne_retrieve` | Added tool's name; must not clash with downstream tools. |
| `mcp_proxy.compact_tools` | true | Drop titles restating names and `$schema`/`$id` from tool schemas. |
| `mcp_proxy.trim_descriptions` | 0 | Share (0..1) of filler words (articles, hedges) dropped from tool descriptions, never schemas or names; deterministic, so the prompt cache holds. 0 off. |
| `mcp_proxy.max_tools` | 0 | More downstream tools than this → `search_tools` + `call_tool`; 0 mirrors them all. |
| `mcp_proxy.rules` | — | Manual rules, first match wins: `{match, action}` with `match` a tool-name glob or `server/tool`, `action` `skip` (results pass untouched), `shrink` (optimize; overrides a later skip) or `lazy` (listed on request only). Rules set on the [MCP review page](cli.md#mcp-review) follow these. |
| `httpproxy.compact_tools` | true | The same for the tools of proxied API requests. |
| `httpproxy.skill_code_lines` | 30 | Code blocks of invoked skill bodies longer than this keep their head and a pointer; 0 off. |
| `httpproxy.max_image_pixels` | 600000 | Downscale tool-result screenshots above this many pixels (proxy and the Claude Read hook); 0 off. |

### Filters

| Option | Default | Meaning |
|---|---|---|
| `bypass.env` | `GASCOIGNE_RAW` | Variable that, when truthy, bypasses every payload. Attr `raw=true` does the same per payload. |
| `minsize.min_tokens` | `200` | Smaller payloads are not worth it and pass through. |
| `history.max_failures` | `2` | Bypass a source once it failed this many times. `gascoigne forget <key>` resets it. |
| `history.gentle_after` | `1` | From this many failures (an agent that fetched the whole original counts as one; partial reads do not) until `max_failures`, a source takes the `gentle` route: the same chain with `*/gentle` instances, three times the caps (log keeps debug and 1000 lines, grep 50 per file, truncate 30000 tokens). `0` turns it off. Failures expire after `failure_ttl`, which puts the source back on the normal route. By hand: `-attr level=gentle`. |
| `history.family_window`, `family_min_runs`, `family_rerequest_rate` | `168h`, `20`, `0.3` | A whole optimizer family (log, test, ...) goes gentle for every source when, within the window, at least that share of at least that many of its runs was fetched raw afterwards (read from the ledger once a minute). `0` rate turns it off. |
| `detect` | — | Tags each block with its `family/dialect` type. No options. |

### Optimizers

Limits that cut content always keep what an agent acts on first (failures, errors, unhealthy
rows, query matches) and mark every gap.

| Optimizer | Option | Default | Meaning |
|---|---|---|---|
| `build` | `max_frame` | 4 | Code frame lines kept per diagnostic (dialects may lower it). |
| `git` | `context_lines` | 1 | Unchanged lines kept around diff changes. |
| | `max_file_lines` | 200 | Diff lines per file; the rest becomes a marker. |
| `grep` | `max_per_file` | 15 | Distinct match lines per file (identical lines merge first). |
| | `max_files` | 100 | Files shown. |
| | `max_line_len` | 160 | Longer matched lines are cut in the middle. |
| `ls` | `sizes_up_to` | 60 | Show file sizes when a listing has at most this many files. |
| | `width` | 120 | Wrap entry lines at this width. |
| | `max_per_dir` | 12 | Files listed per directory in trees and path lists (du keeps twice as many). |
| `json` | see below | | The JSON crusher. |
| `log` | `context` | 2 | Lines kept around warnings and errors. |
| | `drop_debug` | true | Remove DEBUG and TRACE lines. |
| | `max_lines` | 300 | Cap; warnings and errors are kept first. |
| | `passes` | `[entries, units, prefixes]` | Stages that run before templating, always in this order: `entries` (cloud and JSON events become lines), `units` (systemd Starting/Started pairs), `prefixes` (container prefixes cut and relabeled). Drop one to turn it off; unknown or out-of-order names fail at load. |
| | `bursts` | false | A template of 20+ repeats with 80% of them inside a quarter of the log says where: `(×33; mostly lines 661–687)`. |
| | `outliers` | `ratio` | A number in a repeated line stays when it is at least 10x its template's median (`ratio`); `mad` also keeps one with modified z-score above 3.5 and at least 1.5x the median (a 4x latency spike), for templates of 8+ lines. |
| | `rarity` | false | Over `max_lines`, also keep `max_lines/8` entries of the rarest templates (those standing for the fewest lines), beyond head, tail and errors. Off: on system logs, where nearly every line is rare, it adds about a quarter more tokens. |
| | `miner` | `regex` | `regex`: lines repeat when equal after masking numbers, ids and timestamps. `drain`: also when they differ in a few words (host, user); warnings and errors never merge. |
| | `drain_depth`, `drain_similarity`, `drain_max_children` | 4, 0.6, 100 | Drain tuning: tree depth (leading words compared = depth-2), share of equal words needed to join a template, branches per tree node. |
| | `drain_max_vars` | 2 | Drain: most words one template may vary in (0: no limit); lines of free text differing in more words stay apart. |
| | `drain_variants` | 3 | Word variants of one template (users, devices, hosts) that keep a line of their own; later ones fold into one line `(×N; also a, b, +k)` that names them. |
| `cat` | `mode` | `auto` | `auto`, `full`, `clean`, `outline` (see [Source files](source-files.md)). |
| | `clean_min_tokens` | 800 | Auto mode leaves smaller files untouched. |
| | `outline_min_tokens` | 4000 | Auto mode outlines files at least this big. |
| | `min_body` | 4 | Shorter function bodies are kept even in outlines. |
| `data` | `max_rows`, `max_cell` | 30, 60 | CSV/TSV tables. |
| | `max_items` | 20 | Repeated XML siblings and TOML array tables. |
| | `json` | | Crusher options for YAML. |
| `table` | `max_rows` | 30 | Longer tables are sampled; unhealthy rows, anomalies, query matches and ends stay. |
| | `max_cell` | 60 | Longer cells are cut in the middle. |
| `db` | `max_rows`, `max_cell` | 30, 80 | Result sets and document lists. |
| | `plan_min_share` | 0.02 | EXPLAIN nodes under this share of the slowest node's time collapse. |
| `k8s` | `max_items` | 15 | Resource lists (`kind: List`) are sampled; unhealthy items stay. |
| | `max_rows`, `max_cell` | 30, 60 | Tables (`kubectl get`, events, `helm list`). |
| | `notes_lines` | 8 | Helm release NOTES. |
| `cloud` | `max_rows`, `max_cell` | 30, 60 | Tables (`-o table`, `gcloud … list`). |
| | `max_objects` | 30 | Object listings (`aws s3 ls`) are listed in full up to this size. |
| | `json` | | Crusher options for API responses. |
| `infra` | `max_plan_lines` | 300 | Past it, created and updated resources keep their header only; destroys and replacements stay whole. |
| | `diff_context` | 3 | Unchanged lines around `helm diff` changes. |
| `web` | `html.links` | true | Keep hrefs as `[text](url)`; false keeps link text only. |
| | `http.links` | true | Keep hrefs when HTML bodies become markdown. |
| | `http.drop_headers` | built-in list | Response headers (lowercase) that tell an agent nothing. |
| | `http.json` | | Crusher options for JSON bodies. |
| | `aria.max_items`, `aria.head`, `aria.tail` | 20, 10, 4 | Browser snapshots: runs of like siblings keep head, tail and query matches. |
| | `search.max_links` | 12 | Web search results: most links kept per search; over it the best matches of the query stay. |
| `doc` | `max_code_lines` | 40 | Longer code blocks keep head and tail. |
| | `max_tokens` | 5200 | Longer markdown is fitted by whole sections, query matches first. |
| | `man_drop` | built-in list | Man page sections dropped as boilerplate. |
| `prose` | `enabled` | false | Set by `experimental: [prose]`. Prose paragraphs pass a local model, [docs/prose-model.md](prose-model.md). Lossy; the original stays in the ledger. |
| | `model` | kompress-v2-base | Hugging Face name: `kompress-v2-base` (general prose compressor, 274 MB) or `ctxprune-small` (also trained on tool output, logs and code, 563 MB; `gascoigne prose install -name ctxprune-small`). Keeps fewer words at the same threshold, so raise `threshold` to compare. |
| | `device` | auto | `auto` (CUDA or CoreML, else CPU), `cuda`, `coreml` or `cpu`. |
| | `threshold` | 0.5 | Keep score from which a word stays; higher drops more. |
| | `warm` | false | Load the model when the optimizer starts (every `mcp` and server process holds its own copy, about 860MB) instead of on the first prose paragraph. |
| | `min_words` | 40 | Shorter paragraphs stay as they are. |
| | `idle` | 5m | Free the model and its GPU memory after this long without a paragraph; the next one reloads it. `0` keeps it loaded. |
| `test` | `coverage_below` | 80 | Coverage reports list files under this percent; the rest are counted. |
| `data` | `max_output_lines` | 30 | Notebook cell text outputs keep head and tail; tracebacks stay. |
| `trace` | `max_period`, `min_repeats` | 12, 3 | Stack-trace frame cycles up to this long, repeated this often, show once with a count. |
| | `min_goroutines` | 3 | Goroutines on one stack shown once with the others' ids. |
| | `min_frames` | 3 | Shortest run of runtime or framework frames shown as a count. |
| `rerun` | `max_age`, `runs` | 20m, 3 | A re-run in the same session folds lines the last runs showed into a pointer. |
| | `min_lines`, `min_chars` | 4, 200 | Smallest run folded. |
| `pkg` | `tree_depth` | 5 | Dependency trees: packages deeper than this are counted, not listed; packages leading to a query term stay. |
| `task` | — | | No options. |

#### The JSON crusher (`json`, and `json:` under `data`, `cloud`, `web.http`)

| Option | Default | Meaning |
|---|---|---|
| `drop_empty` | true | Remove `null`, `""`, `[]`, `{}`. |
| `max_string` | 300 | Longer strings are cut in the middle. |
| `shorten_hashes` | true | Long hash/base64 tokens (checksums, ids) keep a prefix. |
| `tabulate_min` | 3 | Fewest similar objects worth a table. |
| `lossless_min_saving` | 0.3 | A lossless table is used when it saves at least this share… |
| `lossless_max_tokens` | 2000 | …and stays under this size. |
| `min_items`, `min_tokens` | 5, 200 | Arrays smaller than both are never sampled. |
| `max_items` | 15 | Sample target. |
| `head_share`, `tail_share` | 0.3, 0.15 | Share of the sample taken from each end. |
| `anomaly_std` | 2 | Numeric values beyond this many σ count as anomalies and stay. |
| `relevance_k` | 3 | Best query matches kept. |

Lossless first: similar objects become `{"_cols": […], "_rows": […]}` with constant columns in
`_same` and shared prefixes/suffixes in `_affix`. Only when that is not enough are arrays
sampled; gaps read `… N items omitted`.

### Exporters

| Option | Default | Meaning |
|---|---|---|
| `stdout.hint` | true | Add `[raw:<id>]` when output changed. |

### Tokenizers

Exact counts for `gascoigne tokens`, beside its estimates.

| Option | Default | Meaning |
|---|---|---|
| `tokenizers.anthropic_api_key` | `""` | Claude counts via `count_tokens`; empty uses `$ANTHROPIC_API_KEY`. Keep the file private. |
| `tokenizers.anthropic_model` | `claude-opus-5-5` | Model whose tokenizer counts. |
| `tokenizers.o200k` | true | Count with the GPT-4o family encoding (vocabulary downloaded once to the cache dir). |

## Example: a personal config

Only what differs from the defaults; everything else comes from the built-in config:

```yaml
# ~/.config/gascoigne/config.yaml
extensions:
  ledger: { raw_ttl: 168h }          # keep originals for a week
filters:
  minsize: { min_tokens: 400 }
  history: { max_failures: 2 }
optimizers:
  log: { context: 4, drop_debug: false, max_lines: 500 }
  doc: { max_code_lines: 80, max_tokens: 6000 }
```

`gascoigne config` prints the result.
