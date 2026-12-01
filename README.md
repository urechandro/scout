# scout

MCP server for fast, token-efficient navigation of a Go, TypeScript and C# codebase.
Gives MCP-compatible agents structured symbol lookup instead of broad file reads.

## Install

Requires Go 1.21+. The target codebase must also have Go available (the indexer
shells out to `go list` for type resolution).

```sh
go install github.com/urechandro/scout/cmd/scout@latest
```

## Quick start

```sh
cd /your/project
scout init
```

`scout init` is an interactive TUI wizard that:
- Creates `.scout/` and adds it to `.gitignore`
- Generates `.mcp.json` wired to `scout serve`
- Appends a managed navigation block to `CLAUDE.md` (or `AGENTS.md` for Codex)
- Optionally scaffolds `conventions.yaml`
- Optionally enables semantic search via [Ollama](https://ollama.com/) — see below
- Runs a full index

Then reload your MCP client to pick up the server.

For Codex CLI, use `scout init --agent codex --yes`. In addition to the shared
`.mcp.json`, this writes a managed `[mcp_servers.scout]` entry to the project
`.codex/config.toml` and updates `AGENTS.md`. Existing Codex settings and
unrelated instruction content are preserved. Use `--agent none` for MCP-only
setup.

Navigation observation can be configured in `.scout/config.yaml` while hook
enforcement remains opt-in:

```yaml
navigation:
  enforcement: observe
  max_whole_file_lines: 350
  max_targeted_read_lines: 200
  telemetry_path: .scout/navigation.jsonl
```

Observe mode records proposed decisions but never blocks the underlying read.
Telemetry is newline-delimited JSON with owner-only file permissions and stores
classification metadata, not source contents.
Generated files, assets, and Scout/MCP operations are exempt.

Submit one structured read event from a hook or other integration:

```sh
printf '%s\n' '{"file":"pkg/auth.go","file_type":"source","file_lines":500}' \\
  | scout navigation observe --root /your/project
```

The command emits a JSON decision with `proposed` and `allowed` fields, plus
actionable `guidance` when a block is enforced. An explicit `"override":true`
permits a blocked read while recording `overridden:true`. No source contents
are read or stored by this workflow.

Summarize recorded decisions with `scout stats --root /your/project`, or use
`scout stats --path /path/to/navigation.jsonl` for an unconfigured file.

Pass `--yes` / `-y` to skip the TUI and accept all defaults (CI-safe, semantic search off).

### Semantic search (optional)

If you say yes to the semantic-search prompt, `scout init` writes an
`embedder` block to `.scout/config.yaml`:

```yaml
embedder:
  kind: ollama
  host: http://localhost:11434
  model: nomic-embed-text
```

You'll need Ollama running locally and the model pulled:

```sh
ollama pull nomic-embed-text
```

When the embedder is configured, `scout index` runs an extra pass that
batches every unembedded symbol through Ollama and stores the resulting
vectors. The pass is fault-tolerant: a failing batch is logged and skipped,
not retried, so a misbehaving Ollama never fails the index. Editing a
symbol's signature or docstring invalidates its vector — the next index
run re-embeds only the changed symbols. Full reindexes preserve vectors
for unchanged symbols across the reset, so re-running `scout index` doesn't
re-embed the whole corpus. `scout serve --watch` also re-embeds invalidated
symbols after each debounced reindex.

> **Status:** semantic retrieval is implemented end to end. For discovery
> queries, `get_relevant_context` combines exact-name lookup and FTS candidates
> with a query embedding and cosine search over the stored vectors. Precise
> symbol queries deliberately skip the semantic phase. If Ollama is unavailable,
> times out, or returns incompatible vectors, retrieval continues with the
> deterministic exact-name and FTS path.

## Commands

```
scout init       Bootstrap scout in a new project (interactive TUI)
scout index      Build or update the symbol index
scout reindex    Incrementally reindex specific files
scout serve      Run the MCP server over stdio
scout navigation observe  Classify one structured read event from stdin
scout stats      Summarize local navigation telemetry as JSON
scout session-stats  Summarize Scout session telemetry as JSON
scout doctor     Check repository, index, and navigation telemetry health
```

Run `scout <command> --help` for flags.

`scout doctor --root /your/project` emits machine-readable JSON checks for the
repository root, recognized language manifests, the conventional
`.scout/index.db` schema, local Ollama/MCP/client configuration, watcher state,
and optional navigation telemetry. Missing optional state is reported as a
warning; unreadable or malformed state is reported as an error. Checks are
offline and do not contact Ollama or client processes.

Applications embedding Scout can opt into session telemetry with the
`telemetry` package. It appends one JSON object per call and summarizes
success, failure, response bytes, and estimated tokens for local benchmarks.
To inspect a recorded run:

```sh
scout session-stats --path .scout/session.jsonl
```

Compare runs using the same task set and report total calls, failures, response
bytes, and estimated tokens; keep semantic retrieval and Ollama disabled unless
the benchmark explicitly measures them.

See [the controlled benchmark procedure](docs/benchmarks/scout-vnext.md) for
the fixed task-set and acceptance criteria.

---

## Manual setup

If you prefer to wire things up by hand:

### 1. Index your codebase

```sh
scout index --db /your/project/.scout/index.db --root /your/project
```

With dependency signatures (recommended — makes imported types like `grpc.ClientConn` discoverable):

```sh
scout index --db /your/project/.scout/index.db --root /your/project --deps
```

For TypeScript projects:

```sh
scout index --db /your/project/.scout/index.db --root /your/project \
  --tsconfig /your/project/tsconfig.json
```

For C# solutions, install [csharp-callgraph](https://github.com/urechandro/csharp-callstack)
and restore the solution first:

```sh
dotnet restore /your/project/MyApp.sln
scout index --db /your/project/.scout/index.db --root /your/project \
  --solution /your/project/MyApp.sln
```

Tool flags go inside `--cs-command`, e.g. for solutions with WinForms/WPF
projects on macOS or Linux:

```sh
  --cs-command "csharp-callgraph --property EnableWindowsTargeting=true"
```

A `csharp-callgraph.json` in the solution root describes the codebase's
message sender, handler and trigger types. With it, `get_callers`,
`get_callees`, `get_flow` and `get_impact` follow message flows across queues:
a handler's callers include the methods that publish its message, and a
queue-triggered function's callers include the methods that send to that queue.

Index a TypeScript frontend in the same run (`--tsconfig`) and Scout links an
NSwag-generated client to the backend: `ProductClient.printPriceLabels` gets a
`calls` edge to `ProductController.PrintPriceLabelsAsync`, so a controller
action's callers include the frontend code that uses it.

For incremental reindex (e.g. from a pre-commit hook):

```sh
scout reindex --db /your/project/.scout/index.db \
  --files path/to/changed.go,other.go
```

Call graph method (default `rta`):

| Flag | Description |
|---|---|
| `--method rta` | Precise — recommended for most projects |
| `--method cha` | Fast, conservative — good for large codebases |
| `--method ast` | Fastest, no type info — CI / huge monorepos |

### 2. Wire up Claude Code

Add to `.mcp.json` in your project root:

```json
{
  "mcpServers": {
    "scout": {
      "type": "stdio",
      "command": "scout",
      "args": ["serve", "--db", "/your/project/.scout/index.db",
               "--watch", "/your/project"],
      "env": {}
    }
  }
}
```

If `scout` is not on your `$PATH`, use the full path (e.g. `~/go/bin/scout`).

For TypeScript projects, add `--tsconfig` and optionally `--ts-command`:

```json
{
  "mcpServers": {
    "scout": {
      "type": "stdio",
      "command": "scout",
      "args": ["serve", "--db", "/your/project/.scout/index.db",
               "--watch", "/your/project",
               "--tsconfig", "/your/project/tsconfig.json",
               "--ts-command", "node /path/to/ts-callgraph/dist/cli.js"],
      "env": {}
    }
  }
}
```

For C# solutions, add `--solution` and optionally `--cs-command` the same way.

The `--watch` flag enables live reindexing: Go files update in ~50ms (AST-only),
then a full type-checked reindex runs after a 2s debounce. `.cs` saves trigger
a debounced full re-run of csharp-callgraph, which takes as long as a full C#
index (about 90s on a 66-project solution).

### 3. Add to CLAUDE.md

Add the following to your project's `CLAUDE.md` so Claude Code uses scout
tools instead of defaulting to grep/find/Read:

```markdown
## Scout — codebase navigation (MCP)

Scout is connected via MCP. **Always use scout tools first** — for any question
about the codebase, any task involving Go or proto code, or any exploration.
Do not use grep, find, or Read to explore the codebase when scout tools are
available.

### When to use each tool

| Situation | Tool |
|---|---|
| Any question about the codebase ("how does X work?", "where is Y?", "who calls Z?") | `get_relevant_context` |
| "Follow this pattern" or "add a new RPC" | `get_pattern` |
| Read full source of a specific symbol | `get_body` with symbol ID from a previous result |
| Understand a symbol's callers/callees with full body | `get_flow` |
| Before renaming, changing a type, or modifying a signature | `get_impact` |
| Before adding a new RPC (check what's already missing) | `get_unimplemented` |
| Before implementing a pattern (outbox, pagination, auth) | `get_conventions` |
| Read proto files, go.mod, config, non-Go files | `Read` |

### Playbooks by task type

Each playbook is 2 rounds max. **After each round, stop and ask: "Do I know enough to answer?" If yes, deliver immediately. If you cannot name a specific gap that would change your answer, you know enough.**

**Add new RPC / follow existing pattern:**
1. `get_unimplemented` to confirm it doesn't exist, then `get_pattern` with the closest existing analog (NOT the new RPC name)
2. *Only if* combining patterns from two RPCs: `get_pattern` on the second analog. Do NOT use `get_relevant_context` to search for the new thing — it doesn't exist yet.

**Explore unfamiliar area ("how does X work?"):**
1. `get_relevant_context` with domain terms
2. *Only if* you need source: `get_body` or `get_flow` on 1-2 key symbols

**Rename / change signature / refactor:**
1. `get_impact` — gives full blast radius across proto, generated, impl, and test layers in one call
2. *Only if* you need the source: `get_body` on the function itself

**Implement a cross-cutting pattern for the first time:**
1. `get_conventions` with the pattern name
2. *Only if* examples are unclear: `get_body` on 1-2 examples from results

**When a Scout call returns "not found":** stop. Do NOT fall back to grep/find/Read to chase it down. Either:
- The symbol is an external dependency → describe it from its signature and move on.
- The symbol doesn't exist → tell the user.

Do not explore out of anxiety. Extra rounds add tokens without changing the deliverable.

### Rules

- **Start every task or question with a scout tool call.** Not grep. Not find. Not Read.
- Include specific symbol names in queries when you have them (e.g. "CreateShipmentLeg" not "create shipment leg").
- **One `get_relevant_context` per task.** Never call it more than once. If the first call didn't return what you need, use `get_body`/`get_flow`/`get_callers` on a symbol ID from the results — don't retry with rephrased queries.
- **Follow-up chain: stay in scout.** After get_relevant_context returns symbol IDs:
  - Need source? → `get_body` (NOT Read)
  - Need callers? → `get_callers` (NOT grep)
  - Need callees? → `get_callees` (NOT grep)
  - Need full call context? → `get_flow`
  - Need blast radius? → `get_impact`
- **NEVER use Read on .go or .proto files.** This is absolute. Use `get_body` with the symbol ID instead. `Read` is ONLY for non-code files (go.mod, yaml, config, markdown, Makefile).
- **NEVER use Bash (grep/find/cat) on .go or .proto files.** Use scout tools instead.
- **Do not chase into external dependencies.** If a symbol comes from an external package, its signature from `get_body` is enough. Do NOT grep/find/Read in the Go module cache (`~/go/pkg/mod/`).
- Before changing a function signature, call get_callers to check blast radius.
```

### 4. Inspect the index (optional)

Uses [Datasette](https://datasette.io/) for a browsable UI at http://localhost:8001:

```sh
datasette /your/project/.scout/index.db --host 0.0.0.0 --port 8001
```

Or query directly:

```sh
sqlite3 /your/project/.scout/index.db
SELECT COUNT(*) FROM symbols;
SELECT id, kind, signature FROM symbols LIMIT 20;
SELECT COUNT(*) FROM edges;
```

### 5. Document conventions (optional)

`scout init` can scaffold a `conventions.yaml` for you. Or copy the example manually:

```sh
cp conventions.example.yaml /your/project/conventions.yaml
```

Each entry documents one pattern — name, search terms, description, pseudocode
structure, and example symbol IDs. The indexer loads it automatically on every run.

---

## Tools exposed to MCP clients

| Tool | Purpose |
|---|---|
| `get_relevant_context(query)` | Primary tool. Exact name lookup + FTS + graph expansion + ranking. Returns symbol summaries within a token budget. |
| `get_pattern(task)` | Complete vertical slice: proto RPC → request/response messages → Go implementation, with full source bodies. Use before implementing a new RPC. |
| `get_body(symbol_id)` | Full source of one symbol plus signatures of referenced types/functions. Call only when about to read or edit it. |
| `get_flow(symbol_id)` | Full source of a symbol plus caller/callee summaries in one call. Use instead of separate get_body + get_callers + get_callees. |
| `get_impact(symbol_id)` | Full blast radius across layers. Traces proto↔Go name linkage, generated code, callers, implementors, and tests. Use before renaming or changing a type/field. |
| `get_callers(symbol_id)` | Everything that calls this symbol. Falls back to interface/RPC lookup and body-reference heuristics when call graph edges are missing. |
| `get_callees(symbol_id)` | Everything this symbol depends on. Falls back to body-reference extraction. |
| `get_unimplemented(service)` | Diff a proto service against Go server methods. Returns which RPCs are missing or stubbed. Call before adding a new RPC. |
| `get_conventions(topic)` | Look up a documented architectural pattern by topic. Returns the pattern description, pseudocode structure, and resolved example symbols. |
