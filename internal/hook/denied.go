package hook

import (
	"strings"

	"github.com/demicloud/quartermaster/internal/dlog"
)

// Denied describes a PermissionDenied input as a log event. It keeps the tool
// name, the agent and the reason's label, never the tool input or the free text
// of the reason, which can quote a command.
func Denied(in Input) dlog.Event {
	return dlog.Event{
		Hook:    "permission-denied",
		Verdict: dlog.AutoDenied,
		Rule:    reasonLabel(in.Reason),
		Tool:    cut(in.ToolName, 80),
		Agent:   cut(in.AgentType, 80),
		AgentID: cut(in.AgentID, 80),
	}
}

// reasonLabel is the policy name in "[Name] ...", "no verdict" when auto mode
// could not evaluate the call, else "other".
func reasonLabel(r string) string {
	r = strings.TrimSpace(r)
	if rest, ok := strings.CutPrefix(r, "["); ok {
		if name, _, ok := strings.Cut(rest, "]"); ok && name != "" && len(name) <= 60 && !strings.ContainsAny(name, "\n\r") {
			return name
		}
	}
	if strings.HasPrefix(r, "Auto mode could not evaluate") || strings.HasPrefix(r, "Classifier unavailable") {
		return "no verdict"
	}
	return "other"
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
