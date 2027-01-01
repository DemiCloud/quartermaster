# Changelog

## Unreleased

- Parallel delegations spread across endpoints.
- `qm-ui`: drag endpoints between tiers, edit the ladder in place, pick Claude models from a list,
  generate agents from the ladder.
- `qm-ui`: single-page Overview with charts; auto mode denials are recorded and charted.
- `qm-ui`: inventory file viewer and editor; enable and disable skills, agents, MCP servers and hooks.
- Fixed: `qm auth test` accepts the keyring's encrypted store.
- Fixed: the handoff resumes after `/clear` without waiting for a prompt.

## v0.6.1 - 2026-12-23

- `qm-ui` installs and uninstalls hooks from the File menu, after a dry-run confirmation.

## v0.6.0 - 2026-12-23

- Native `qm` on Windows.

## v0.5.1 - 2026-12-23

- Windows release builds include `qm-ui.exe`; `qm-ui` captures crashes.
- Fixed: WSL targets are rescanned off the UI thread.

## v0.5.0 - 2026-12-22

- `go-fmt` and `go-check` hooks for Go repositories.

## v0.4.2 - 2026-12-22

- Credentials are stored in the OS keyring when one is available.
- `qm-ui`: local and WSL targets, Policy tab, more delegation tabs.
- Fixed: the credential file is not refused on Windows for Unix modes.

## v0.4.1 - 2026-12-21

- Fixed: the `qm-ui` delegation tab ignores hook and outcome rows.

## v0.4.0 - 2026-12-21

- `qm policy simulate` dry-runs the pretool hooks.
- `qm outcome --check` records verifications.
- `qm stats`: task class, supervisor model, rework and outcome coverage.

## v0.3.2 - 2026-12-21

- Autonomous, checkpoint and handoff hooks.
- Non-loopback backends are skipped when a prompt contains secrets.
- `qm delegate` treats input as private unless `--public` is given.
- Fixed: terminal escapes are stripped from delegated output; the delegation log is 0600.

## v0.3.1 - 2026-12-21

- Claude token usage from session transcripts in `qm stats`.

## v0.3.0 - 2026-12-21

- Per-tier prices, p95 latency and net savings in `qm stats`.
- `ladder.shadow` logs `would_deny` instead of denying.

## v0.2.0 - 2026-12-21

- Hook denies, errors and bypasses are logged and reported in `qm stats`.

## v0.1.0 - 2026-12-21

- First release: ladder policy, hooks, reversible installer, `qm delegate`, MCP server,
  credential store, inventory, `qm stats` and `qm-ui`.
