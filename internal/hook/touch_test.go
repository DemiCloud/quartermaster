package hook

import (
	"testing"
	"time"
)

func TestTouchCheck(t *testing.T) {
	type step struct {
		tool, path, agent string
		at                time.Duration
		want              string // agent_id of the reworked subagent, or empty
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"main re-edits worker path", []step{
			{"Edit", "/r/a.go", "w1", 0, ""},
			{"Edit", "/r/a.go", "", time.Minute, "w1"},
		}},
		{"different path", []step{
			{"Write", "/r/a.go", "w1", 0, ""},
			{"Edit", "/r/b.go", "", time.Minute, ""},
		}},
		{"outside window", []step{
			{"Edit", "/r/a.go", "w1", 0, ""},
			{"Edit", "/r/a.go", "", 11 * time.Minute, ""},
		}},
		{"main then main is not rework", []step{
			{"Edit", "/r/a.go", "", 0, ""},
			{"Edit", "/r/a.go", "", time.Minute, ""},
		}},
		{"worker after worker is not main rework", []step{
			{"Edit", "/r/a.go", "w1", 0, ""},
			{"Edit", "/r/a.go", "w2", time.Minute, ""},
		}},
		{"read is ignored", []step{
			{"Edit", "/r/a.go", "w1", 0, ""},
			{"Read", "/r/a.go", "", time.Minute, ""},
		}},
	}
	base := time.Unix(1_700_000_000, 0)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := Touch{StateDir: t.TempDir()}
			for i, s := range tc.steps {
				c.Now = base.Add(s.at)
				in := Input{ToolName: s.tool, ToolInput: map[string]any{"file_path": s.path}, SessionID: "s1", AgentID: s.agent}
				if got := TouchCheck(in, c); got != s.want {
					t.Errorf("step %d: got %q, want %q", i, got, s.want)
				}
			}
		})
	}
}

func TestTouchCheckNoState(t *testing.T) {
	in := Input{ToolName: "Edit", ToolInput: map[string]any{"file_path": "/r/a.go"}}
	if TouchCheck(in, Touch{}) != "" {
		t.Error("no StateDir must report no signal")
	}
}
