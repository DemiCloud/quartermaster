# quartermaster: Agent / Contributor Instructions

`qm` is a control plane for Claude Code: a ladder policy (local model, free APIs, Haiku, Sonnet),
hooks that enforce it, an MCP `delegate` tool, delegation/token telemetry, and a reversible
settings installer. Go 1.25, `CGO_ENABLED=0`, static binaries: `cmd/qm` (CLI, hooks, MCP) and
`cmd/qm-ui` (DemiGlass GUI). It extends Claude Code; it never replaces it.

Exercise independent technical judgment: raise concerns and advocate for the better approach
rather than agreeing passively.

## Commands

```bash
make build     # -> build/qm
make test && make vet
make install   # copy build/qm to $(BINDIR), default ~/.local/bin
make release   # multi-platform binaries + checksums.txt -> dist/
make release-windows  # release plus qm-ui.exe (windowsgui); use this for tagged releases
make clean
```

- Never build into the repo root; use `make` or `go build -o build/qm ./cmd/qm/`.

## Git

- Commit after every meaningful change. Run `make test && make vet` first; never commit failing tests.
- Never push unless the user asks.
- Conventional commits: `feat:` `fix:` `refactor:` `docs:` `build:` `chore:`.
- No real names, personal emails, hostnames or home paths in code, tests, fixtures or docs; use Alice/Bob, `example.com`, RFC 5737 ranges.

## Layout

- `cmd/qm/main.go`: CLI dispatch (pflag); only place that wires packages together
- `cmd/qm/delegate.go`: `qm delegate` dispatcher (walks tiers, logs attempts, touches markers)
- `internal/dlog`: delegation event log (JSONL, append-only)
- `internal/stats`: report over the log
- `internal/policy`: ladder.toml loader (strict; unknown keys error)
- `internal/cred`: credential store (0600 file) and `store:`/`env:`/`cmd:` reference resolver; never prints values
- `internal/backend`: OpenAI-compatible chat client (openai, ollama, llamacpp, cloudflare classes); caller resolves credentials
- `internal/inventory`: read-only scan of skills, agents, plugins, MCP servers, hooks in a Claude config dir
- `internal/install`: settings.json hook installer (order-preserving JSON, manifest, three-way uninstall)
- `internal/hook`: hook input parsing, ladder check, usage recording
- `internal/secrets`: credential detector for prompts (kinds only, never values); non-loopback backends are skipped on a hit
- `internal/sanitize`: strips terminal escapes/control chars from delegated output
- `internal/lintctx`: CLAUDE.md/AGENTS.md size budget check and cross-file duplicate lines
- `internal/paths`: per-user directory resolution (state dir); shared by `cmd/qm` and `cmd/qm-ui`
- `internal/version`: ldflags-injected build metadata
- `.scratch/` (design, build plan, journals) and `.wiki/` (wiki clone) are gitignored

## Rules

- `internal/*` packages never import each other, except the leaf data package `internal/dlog` (event types), which any package may import; only `cmd/*` wires the rest.
- Hooks fail open: any internal error exits 0 with no output. A qm bug must never block a session.
- Hooks never write inside the user's repo; state lives in XDG dirs. Sole exception: `go-fmt` runs gofmt on the one `.go` file just edited.
- Help output is man-page brief: one-line description, usage line, one-line flags. No prose or examples.
- New flag: update the `FlagSet` and its usage text together.
- Version vars are set only via `-ldflags`; `version.Print()` is the only reader.
- Tests use real temp dirs and commands, table-driven, no shell mocks.
- Anything that edits a user's `settings.json` must be reversible (manifest, backup, hash-checked uninstall).

## Read when relevant

Design notes live in the local-only `.scratch/` (design.md, build.md, decisions.md). Anything that
stabilizes moves to `docs/dev/` and gets a row here.

| Doc | Covers |
|---|---|
| `docs/dev/events.md` | delegation log schema: run model, shipped vs planned fields, metrics |
