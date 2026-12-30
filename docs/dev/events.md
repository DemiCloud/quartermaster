# Delegation events

Log: `$QM_LOG` or `~/.local/share/delegation/log.jsonl`. Append-only JSONL, one `dlog.Event` per line.
Readers skip malformed lines; new fields are additive and `omitempty`, so old logs stay valid.

## Run model

A delegation run has one `id`, shared by every event it produces. Events of a run:

| Event | Row shape | Status |
|---|---|---|
| attempt | `id`, `tier`, `model`, `ok`, tokens, `secs`; `skipped` set when a backend was passed over | shipped |
| escalation | `id`, `escalated=true`; the run fell through every tier | shipped |
| class | `class` on attempt and escalation rows: caller-declared (`--class`, MCP `class`), `[a-z0-9_-]{1,24}`; never inferred | shipped |
| sup | `sup` on attempt and escalation rows: supervisor model that issued the delegation, self-reported (`--sup`, MCP `sup`), same shape as class; not verified | shipped |
| outcome | `id`, `outcome` = accepted / reworked / rejected, reported after the fact (`qm outcome`, MCP) | shipped |
| verified | on an outcome: `verified` (pointer bool) and `check_by`, set by `qm outcome --check CMD [--check-by WHO]`; qm runs CMD via `sh -c` and records exit 0. CLI only, not MCP; worker-authored checks are discounted | shipped |
| method | on an outcome: `method` = explicit for every report made through `qm outcome` or MCP; `inferred` is reserved and nothing writes it yet. Inferred is the weakest signal and must be labeled wherever shown | shipped (explicit only) |
| agent_id | `agent_id` on claude-sub rows: Claude Code's id for the subagent run, taken from `tool_response.agentId`; present only for async spawns | shipped |
| hook | `hook`, `verdict`, `rule`; no `id` | shipped |
| auto mode denial | hook event with `hook=permission-denied`, `verdict=auto_denied`: `tool` (name), `rule` (the reason's `[label]`, else `no verdict` or `other`), `agent`, `agent_id`. Never the tool input or the reason's free text; no delegation `id`. Shown apart from qm's own hook verdicts | shipped |
| rework signal | hook event with `verdict=rework`, `rule=same-path`: the main session edited a path a subagent edited within 10m. `agent_id` names the reworked subagent; no delegation `id`. Shown in `qm stats` as one labeled inferred line, joined to claude-sub rows by `agent_id`, not in the hook table | shipped |

Escalation within a run is flat: later attempts share the `id`. There is no `parent_id`; add one only
if a run ever spawns a child run.

## Planned fields

Needed to learn which strategies work. Each is optional and additive.

| Field | Meaning | Reliability |
|---|---|---|
| `method=inferred` | an outcome inferred from behavior (no rework of the same paths within N turns) | inferred is weakest; always label it |

## Metrics

Shipped in `qm stats`: per tier, counts of accepted / reworked / rejected outcomes and escalations.
Also shipped: outcome coverage, and per-class and per-sup tables (runs, accepted, reworked, rejected).
Planned: the same as rates, plus rework cost (supervisor tokens after a rejected or
escalated run). They answer whether a rung pays for itself.

Outcomes only exist when someone reports them, so coverage (runs with an outcome / all runs) must be
shown next to any rate.

Policy changes derived from them are proposals the user approves. Policy stays data; nothing routes
automatically.
