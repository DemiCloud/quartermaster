package hook

import (
	"encoding/json"
	"io"
)

// Input is the JSON Claude Code sends a hook on stdin.
type Input struct {
	ToolName     string         `json:"tool_name"`
	ToolInput    map[string]any `json:"tool_input"`
	ToolResponse any            `json:"tool_response"`
	CWD          string         `json:"cwd"`
	AgentType    string         `json:"agent_type"`
}

// ParseInput decodes a hook Input from r.
func ParseInput(r io.Reader) (Input, error) {
	var in Input
	err := json.NewDecoder(r).Decode(&in)
	return in, err
}

// Decision is a PreToolUse deny.
type Decision struct{ Reason string }

// JSON renders {"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":<Reason>}}
func (d Decision) JSON() []byte {
	type hookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	}
	out := struct {
		HookSpecificOutput hookSpecificOutput `json:"hookSpecificOutput"`
	}{
		HookSpecificOutput: hookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "deny",
			PermissionDecisionReason: d.Reason,
		},
	}
	b, err := json.Marshal(out)
	if err != nil {
		return []byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":""}}`)
	}
	return b
}
