package main

import (
	"path/filepath"
	"strings"

	"github.com/demicloud/quartermaster/internal/inventory"
)

// hookInfo is a hook in plain words.
type hookInfo struct {
	Name    string // short name shown in the table
	Matcher string
	Command string
	When    string // when Claude Code runs it
	Does    string // one line
	Long    string // what it blocks or changes, and how to get past it
}

// qmHooks describes the hooks shipped in qm (see cmd/qm runHook).
var qmHooks = map[string]struct{ does, long string }{
	"permission-denied": {"Records what auto mode blocked",
		"When Claude Code's auto mode denies a tool call, records the tool name and the reason label for the Overview. The command or file is not recorded, and the denial stands."},
	"pretool-agent": {"Blocks a subagent until the required tiers were tried",
		"Before Claude starts a subagent, checks that every tier marked Required was tried (or skipped on purpose) recently. If not, the spawn is denied with a reason. Agent types listed as exempt in the ladder pass."},
	"pretool-bash": {"Blocks shell commands that do file reads or writes",
		"Denies Bash commands such as cat, grep or heredocs when Claude Code has a built-in tool for the job. Claude can retry with a trailing \"# builtin-insufficient: reason\" comment."},
	"pretool-file": {"Asks Claude to delegate large reads and writes",
		"Before Read, Edit or Write: when the read or write is large, Claude is told to consider cheaper tiers first. Writing reasons to .scratch/ladder-ack lets it through. Also notes when the main session rewrites a file a subagent just edited (the Rework tab)."},
	"pretool-edit": {"Adds per-language coding rules before edits",
		"The first time a session edits a file of a language, adds that language's rule text to Claude's context. Never blocks."},
	"posttool": {"Records delegations in the log",
		"After a subagent or Bash call, records Claude subagent and Kaggle delegations so the Delegation tab can count them. Never blocks."},
	"go-fmt": {"Runs gofmt on the Go file just edited",
		"After an edit to a .go file, rewrites that one file with gofmt."},
	"go-check": {"Stops Claude finishing while Go checks fail",
		"When Claude finishes a turn, runs vet, lint and tests for Go packages with uncommitted changes, and makes Claude continue if they fail."},
	"autonomous-start": {"Turns on unattended mode from your prompt",
		"A prompt such as \"going to bed\" arms unattended mode; \"stop\" or \"I'm back\" disarms it."},
	"autonomous-stop": {"Keeps Claude working in unattended mode",
		"While unattended mode is armed, refuses to let Claude stop unless .scratch/BLOCKED exists or a background queue is running."},
	"checkpoint-stop": {"Makes Claude write a handoff at large context",
		"Before waiting on you with a large context, asks Claude to write its state to a handoff file."},
	"session-handoff": {"Restores the handoff after clear or compact",
		"At the start of a cleared or compacted session, gives Claude .scratch/HANDOFF.md once. After /clear (--wake) Claude resumes it without waiting for you."},
}

// eventWhen says when Claude Code fires a hook event.
var eventWhen = map[string]string{
	"PreToolUse":       "Before a tool runs",
	"PostToolUse":      "After a tool runs",
	"UserPromptSubmit": "When you send a prompt",
	"Stop":             "When Claude finishes a turn",
	"SubagentStop":     "When a subagent finishes",
	"SessionStart":     "When a session starts",
	"SessionEnd":       "When a session ends",
	"PreCompact":       "Before the context is compacted",
	"Notification":     "When Claude Code notifies you",
}

// describeHook explains one hook of an event.
func describeHook(event, matcher, command string) hookInfo {
	h := hookInfo{Matcher: matcher, Command: command, When: eventWhen[event]}
	if h.When == "" {
		h.When = "On " + event
	}
	if matcher != "" {
		h.When += " (" + matcher + ")"
	}
	f := strings.Fields(command)
	for i := 0; i+2 < len(f); i++ {
		bin := strings.TrimSuffix(filepath.Base(strings.Trim(f[i], `"'`)), ".exe")
		if bin != "qm" || f[i+1] != "hook" {
			continue
		}
		if d, ok := qmHooks[f[i+2]]; ok {
			h.Name, h.Does, h.Long = f[i+2], d.does, d.long
			return h
		}
	}
	h.Name = event + " command"
	if len(f) > 0 {
		h.Name = filepath.Base(strings.Trim(f[0], `"'`))
	}
	h.Does = "Custom command: " + command
	h.Long = "This hook is not part of qm, so qm cannot say what it does. Its command is below."
	return h
}

// hookKey identifies a hook item: event names repeat.
func hookKey(it inventory.Item) string {
	return it.Name + "\x00" + it.Detail + "\x00" + stateOf(it)
}
