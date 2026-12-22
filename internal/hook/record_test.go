package hook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/demicloud/quartermaster/internal/dlog"
)

func TestRecord(t *testing.T) {
	yes := true
	cases := []struct {
		name    string
		in      Input
		wantNil bool // no log file expected
		want    dlog.Event
	}{
		{
			name: "agent with usage",
			in: Input{
				ToolName:  "Agent",
				ToolInput: map[string]any{"model": "claude-sonnet-4-5", "subagent_type": "general-purpose"},
				ToolResponse: map[string]any{
					"usage": map[string]any{
						"input_tokens":                100.0,
						"cache_read_input_tokens":     50.0,
						"cache_creation_input_tokens": 25.0,
						"output_tokens":               40.0,
					},
					"totalTokens": 215.0,
				},
				CWD: "/home/u/proj",
			},
			want: dlog.Event{Tier: "claude-sub", Model: "claude-sonnet-4-5", Agent: "general-purpose", OK: &yes, Tin: 175, Tout: 40, Total: 215, CWD: "proj"},
		},
		{
			name: "agent without usage falls back to totalTokens",
			in: Input{
				ToolName:  "Agent",
				ToolInput: map[string]any{"subagent_type": "researcher"},
				ToolResponse: map[string]any{
					"usage":       map[string]any{},
					"totalTokens": 12.0,
				},
				CWD: "/a/b/c",
			},
			want: dlog.Event{Tier: "claude-sub", Model: "researcher", Agent: "researcher", OK: &yes, Tin: 0, Tout: 0, Total: 12, CWD: "c"},
		},
		{
			name: "async launch carries agentId",
			in: Input{
				ToolName:     "Agent",
				ToolInput:    map[string]any{"subagent_type": "scout", "model": "haiku"},
				ToolResponse: map[string]any{"status": "async_launched", "agentId": "a77ab4a456d2890db"},
				CWD:          "/a/b/c",
			},
			want: dlog.Event{Tier: "claude-sub", Model: "haiku", Agent: "scout", AgentID: "a77ab4a456d2890db", OK: &yes, CWD: "c"},
		},
		{
			name: "agent with no response at all",
			in: Input{
				ToolName:  "Agent",
				ToolInput: map[string]any{},
				CWD:       "/x",
			},
			want: dlog.Event{Tier: "claude-sub", Model: "inherit", Agent: "", OK: &yes, Tin: 0, Tout: 0, Total: 0, CWD: "x"},
		},
		{
			name: "kaggle command",
			in: Input{
				ToolName:  "Bash",
				ToolInput: map[string]any{"command": "cd /tmp && kaggle datasets list -s mnist"},
				CWD:       "/home/u/work",
			},
			want: dlog.Event{Tier: "kaggle", OK: &yes, Cmd: "datasets list", CWD: "work"},
		},
		{
			name:    "non-kaggle bash",
			in:      Input{ToolName: "Bash", ToolInput: map[string]any{"command": "ls -la"}},
			wantNil: true,
		},
		{
			name:    "kaggle as word inside another command does not match",
			in:      Input{ToolName: "Bash", ToolInput: map[string]any{"command": "echo kaggle"}},
			wantNil: true,
		},
		{
			name:    "other tool",
			in:      Input{ToolName: "Read", ToolInput: map[string]any{"file_path": "/etc/hosts"}},
			wantNil: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "log.jsonl")
			if err := Record(tc.in, logPath); err != nil {
				t.Fatalf("Record: %v", err)
			}
			if tc.wantNil {
				if _, err := os.Stat(logPath); !os.IsNotExist(err) {
					t.Fatalf("want no log file, stat err = %v", err)
				}
				return
			}
			evs, err := dlog.ReadAll(logPath)
			if err != nil {
				t.Fatalf("ReadAll: %v", err)
			}
			if len(evs) != 1 {
				t.Fatalf("got %d events, want 1", len(evs))
			}
			got := evs[0]
			if got.Tier != tc.want.Tier {
				t.Errorf("Tier = %q, want %q", got.Tier, tc.want.Tier)
			}
			if got.Model != tc.want.Model {
				t.Errorf("Model = %q, want %q", got.Model, tc.want.Model)
			}
			if got.Agent != tc.want.Agent {
				t.Errorf("Agent = %q, want %q", got.Agent, tc.want.Agent)
			}
			if got.AgentID != tc.want.AgentID {
				t.Errorf("AgentID = %q, want %q", got.AgentID, tc.want.AgentID)
			}
			if got.Cmd != tc.want.Cmd {
				t.Errorf("Cmd = %q, want %q", got.Cmd, tc.want.Cmd)
			}
			if got.CWD != tc.want.CWD {
				t.Errorf("CWD = %q, want %q", got.CWD, tc.want.CWD)
			}
			if got.Tin != tc.want.Tin {
				t.Errorf("Tin = %d, want %d", got.Tin, tc.want.Tin)
			}
			if got.Tout != tc.want.Tout {
				t.Errorf("Tout = %d, want %d", got.Tout, tc.want.Tout)
			}
			if got.Total != tc.want.Total {
				t.Errorf("Total = %d, want %d", got.Total, tc.want.Total)
			}
			if got.OK == nil || !*got.OK {
				t.Errorf("OK = %v, want true", got.OK)
			}
			if got.TS == 0 {
				t.Error("TS = 0, want set by Append")
			}
		})
	}
}
