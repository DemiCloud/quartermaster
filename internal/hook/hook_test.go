package hook

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseInput(t *testing.T) {
	in, err := ParseInput(strings.NewReader(`{
		"tool_name": "Agent",
		"tool_input": {"subagent_type": "general-purpose", "model": "claude-sonnet-4-5"},
		"tool_response": {"usage": {"input_tokens": 10}},
		"cwd": "/home/u/proj",
		"agent_type": "general-purpose"
	}`))
	if err != nil {
		t.Fatalf("ParseInput: %v", err)
	}
	if in.ToolName != "Agent" {
		t.Errorf("ToolName = %q, want Agent", in.ToolName)
	}
	if got := in.ToolInput["subagent_type"]; got != "general-purpose" {
		t.Errorf("subagent_type = %v, want general-purpose", got)
	}
	if in.CWD != "/home/u/proj" {
		t.Errorf("CWD = %q, want /home/u/proj", in.CWD)
	}
}

func TestParseInputBadJSON(t *testing.T) {
	if _, err := ParseInput(strings.NewReader("{not json")); err == nil {
		t.Fatal("ParseInput on bad JSON: want error, got nil")
	}
}

func TestDecisionJSON(t *testing.T) {
	d := Decision{Reason: "ladder not satisfied"}
	b := d.JSON()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	ho, ok := m["hookSpecificOutput"].(map[string]any)
	if !ok {
		t.Fatalf("missing hookSpecificOutput in %s", b)
	}
	if ho["hookEventName"] != "PreToolUse" {
		t.Errorf("hookEventName = %v, want PreToolUse", ho["hookEventName"])
	}
	if ho["permissionDecision"] != "deny" {
		t.Errorf("permissionDecision = %v, want deny", ho["permissionDecision"])
	}
	if ho["permissionDecisionReason"] != "ladder not satisfied" {
		t.Errorf("permissionDecisionReason = %v, want %q", ho["permissionDecisionReason"], "ladder not satisfied")
	}
}
