package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Touch configures same-path rework detection.
type Touch struct {
	StateDir string        // per-session edit history; required
	Now      time.Time     // default time.Now()
	Window   time.Duration // default 10m
}

type touchEntry struct {
	T     int64  `json:"t"`
	Path  string `json:"p"`
	Agent string `json:"a,omitempty"` // agent_id of a subagent; empty for the main session
}

// TouchCheck records an Edit or Write and reports a rework signal: the main
// session edited a path that a subagent edited within the window. It is an
// inferred, weak signal, and it can't name the delegation behind the worker.
// Any other call, or any state error, reports false.
func TouchCheck(in Input, c Touch) bool {
	path := in.FilePath()
	if (in.ToolName != "Edit" && in.ToolName != "Write") || path == "" || c.StateDir == "" {
		return false
	}
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	window := orDefault(c.Window, 10*time.Minute)
	sid := filepath.Base(in.SessionID)
	if in.SessionID == "" || sid == "." || sid == string(filepath.Separator) {
		sid = "x"
	}
	st := filepath.Join(c.StateDir, sid+".json")
	var old, keep []touchEntry
	if b, err := os.ReadFile(st); err == nil {
		_ = json.Unmarshal(b, &old)
	}
	rework := false
	for _, e := range old {
		if now.Unix()-e.T >= int64(window.Seconds()) {
			continue
		}
		keep = append(keep, e)
		if in.AgentID == "" && e.Agent != "" && e.Path == path {
			rework = true
		}
	}
	keep = append(keep, touchEntry{T: now.Unix(), Path: path, Agent: in.AgentID})
	if b, err := json.Marshal(keep); err == nil && os.MkdirAll(c.StateDir, 0o755) == nil {
		_ = os.WriteFile(st, b, 0o644)
	}
	return rework
}
