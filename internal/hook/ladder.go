package hook

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Markers configures the ladder check.
type Markers struct {
	Dir string
	Now time.Time
	// Zero values fall back to the defaults (30m, 30m, 12h, built-in exempt list).
	LocalWindow, FreeWindow, SkipLocalWindow time.Duration
	Exempt                                   []string
}

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

func (m Markers) exempt(agent string) bool {
	if m.Exempt == nil {
		return exemptAgents[agent]
	}
	for _, e := range m.Exempt {
		if e == agent {
			return true
		}
	}
	return false
}

// DefaultMarkerDir returns the default marker directory, ~/.cache/ladder.
func DefaultMarkerDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".cache", "ladder")
	}
	return filepath.Join(home, ".cache", "ladder")
}

// exemptAgents are subagent types that bypass the ladder check.
var exemptAgents = map[string]bool{
	"web-fetch":         true,
	"claude-code-guide": true,
	"statusline-setup":  true,
}

// fresh reports whether the marker at Dir/name was modified within window of Now.
// A directory marker is fresh if ANY entry's mtime is within window; a file
// marker is fresh if its mtime is within window. Any error yields false.
func (m Markers) fresh(name string, window time.Duration) bool {
	fi, err := os.Stat(filepath.Join(m.Dir, name))
	if err != nil {
		return false
	}
	now := m.Now
	if now.IsZero() {
		now = time.Now()
	}
	if fi.IsDir() {
		entries, err := os.ReadDir(filepath.Join(m.Dir, name))
		if err != nil {
			return false
		}
		for _, e := range entries {
			ei, err := e.Info()
			if err != nil {
				continue
			}
			if now.Sub(ei.ModTime()) <= window {
				return true
			}
		}
		return false
	}
	return now.Sub(fi.ModTime()) <= window
}

// LadderCheck enforces the local/free ladder before an Agent spawn.
// It returns nil to allow, or a Decision denying the spawn.
func LadderCheck(in Input, m Markers) *Decision {
	if in.ToolInput != nil {
		if st, ok := in.ToolInput["subagent_type"].(string); ok && m.exempt(st) {
			return nil
		}
	}
	localOK := m.fresh("local", orDefault(m.LocalWindow, 30*time.Minute)) || m.fresh("skip-local", orDefault(m.SkipLocalWindow, 12*time.Hour))
	freeOK := m.fresh("free", orDefault(m.FreeWindow, 30*time.Minute))
	if localOK && freeOK {
		return nil
	}
	local := 0
	if localOK {
		local = 1
	}
	free := 0
	if freeOK {
		free = 1
	}
	reason := fmt.Sprintf(
		`Ladder check (local=%d, free=%d). Claude tokens are the last resort. Actually run `+"`local-agent`"+` (skill) and `+"`free-ask`"+` (no secrets/personal data/genuinely private-repo code; code from a public or to-be-public repo is fine even if unpushed) on this task or a slice of it, then re-spawn. Typing a reason does not unlock this; only a real recent run does. If free-ask exits 75 or local-agent fails, that still counts as tried.`,
		local, free)
	return &Decision{Reason: reason}
}
