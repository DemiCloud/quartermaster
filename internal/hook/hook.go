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
	AgentID      string         `json:"agent_id"`
	SessionID    string         `json:"session_id"`

	Prompt               string `json:"prompt"`
	StopHookActive       bool   `json:"stop_hook_active"`
	LastAssistantMessage string `json:"last_assistant_message"`
	TranscriptPath       string `json:"transcript_path"`
	Reason               string `json:"reason"` // PermissionDenied only
}

// Command returns tool_input.command, or "" if absent.
func (i Input) Command() string {
	s, _ := i.ToolInput["command"].(string)
	return s
}

// FilePath returns tool_input.file_path, or "" if absent.
func (i Input) FilePath() string {
	s, _ := i.ToolInput["file_path"].(string)
	return s
}

// ContextJSON renders PreToolUse output that adds text to the model's context.
func ContextJSON(text string) []byte {
	out := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":     "PreToolUse",
		"additionalContext": text,
	}}
	b, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return b
}

// ParseInput decodes a hook Input from r.
func ParseInput(r io.Reader) (Input, error) {
	var in Input
	err := json.NewDecoder(r).Decode(&in)
	return in, err
}

// Decision is a PreToolUse deny.
type Decision struct{ Reason, Rule string }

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
