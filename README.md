# quartermaster

[![ci](https://github.com/DemiCloud/quartermaster/actions/workflows/ci.yml/badge.svg)](https://github.com/DemiCloud/quartermaster/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/DemiCloud/quartermaster)](https://github.com/DemiCloud/quartermaster/releases)
[![license](https://img.shields.io/github/license/DemiCloud/quartermaster)](LICENSE)

Control plane for Claude Code: a delegation ladder (local model, free APIs, Haiku, Sonnet),
hooks that enforce it, and telemetry that shows whether delegating actually saves anything.

Claude Code (CLI, desktop, VS Code) stays the supervisor. `qm` extends it through hooks,
an MCP server and local files; it does not replace it.

Status: pre-1.0. Policy and flag formats may change.

An example ladder; tiers are defined in `ladder.toml`:

```mermaid
flowchart LR
    task([task]) --> local[local model]
    local -->|not enough| free[free APIs]
    free -->|not enough| haiku[Haiku]
    haiku -->|not enough| sonnet[Sonnet]
    sonnet -->|not enough| sup[supervising session]
```

## Install

Requires Go 1.25. Builds are static (`CGO_ENABLED=0`).

    make build      # -> build/qm
    make install    # copy to ~/.local/bin

`qm-ui` is an optional DemiGlass window onto the inventory and delegation log.

## Use

    qm policy check      # validate ~/.config/quartermaster/ladder.toml
    qm policy simulate   # dry-run the hooks on a tool call
    qm auth set NAME     # store a backend credential (0600 file)
    qm delegate          # run a stdin prompt down the tier ladder
    qm mcp               # serve the delegate tool over MCP stdio
    qm stats             # delegation report + Claude token usage from session transcripts
    qm doctor            # check installed hooks

Hooks edit `settings.json`, always reversibly:

    qm install --dry-run   # show changes, write nothing
    qm install
    qm uninstall           # removes only what qm installed, keeping your other edits

Installed hooks:

- `pretool-agent`: deny a subagent spawn until the required cheaper tiers were tried
- `pretool-bash`: deny shell file I/O that a built-in tool handles
- `pretool-file`: checkpoint on large Read/Edit/Write
- `pretool-edit`: inject per-language rules once per session
- `posttool`: record delegation and token usage
- `autonomous-start`, `autonomous-stop`: keep working while you are away, until you return
- `checkpoint-stop`: write a handoff when the context grows large
- `session-handoff`: inject `.scratch/HANDOFF.md` after `/clear` (and resume it) or compaction

Hooks fail open: an internal error exits 0 with no output, so a qm bug never blocks a session.
Hooks never write inside your repo; state lives in XDG directories.

Policy keys (`ladder.toml`):

| Key | Meaning |
| --- | --- |
| `[ladder] window` | how recently a required tier must have been tried (default 30m) |
| `[ladder] skip_window` | how long a skip marker excuses a tier (default 12h) |
| `[ladder] exempt_agents` | agent types the ladder never blocks |
| `[ladder] shadow` | log `would_deny` instead of denying |
| `[ladder] baseline` | tier whose price offloaded work would otherwise have cost; enables savings in `qm stats` |
| `[ladder] baseline_in`, `baseline_out` | alternative to `baseline`: a USD per million price pair, for when no tier carries the Claude price |
| `[[backend]] public_only` | the backend only receives input marked `--public`; `qm policy check` warns on remote backends without it |
| `[[tier]] price_in`, `price_out` | USD per million input/output tokens; 0 means free or unpriced |

`qm delegate` treats input as private unless you pass `--public`: `public_only` backends are
skipped. If the prompt looks like it contains a credential, every non-loopback backend is skipped
too, whatever the flag; only the kind is reported, never the value.

`qm inventory` lists skills, agents, plugins, MCP servers and hooks. `qm lint context` checks
CLAUDE.md/AGENTS.md files against a size budget. `qm batch` runs a Python script on a free
Kaggle kernel.

## Development

See `AGENTS.md`.

    make test && make vet

## License

MIT. See `LICENSE`.
