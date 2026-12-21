# quartermaster

Control plane for Claude Code: a delegation ladder (local model, free APIs, Haiku, Sonnet),
hooks that enforce it, and telemetry that shows whether delegating actually saves anything.

Claude Code (CLI, desktop, VS Code) stays the supervisor. `qm` extends it through hooks,
an MCP server and local files; it does not replace it.

Status: early development. See `AGENTS.md` for build commands.

    make build      # -> build/qm
    make test

## License

TBD.
