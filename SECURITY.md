# Security Policy

## Supported versions

Only the latest release receives security fixes.

## Reporting a vulnerability

Do not open a public issue. Use "Report a vulnerability" on the repository's
[Security tab](https://github.com/DemiCloud/quartermaster/security).

Include the `qm --version` output, the operating system and the steps to reproduce.

## In scope

`qm` installs hooks into Claude Code and sends prompts to model backends. Reports of
particular interest:

- a stored credential being printed, logged or readable by another user
- private or credential-bearing input reaching a backend that should have been skipped
- `qm install` or `qm uninstall` damaging `settings.json`
- a hook running unintended commands or writing outside its documented locations
- terminal escape sequences in delegated output reaching the terminal
