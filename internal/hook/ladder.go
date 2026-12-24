package hook

import (
	"fmt"
	demibase "github.com/DemiCloud/DemiBase"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Requirement is a tier that must have been tried recently. Its marker is
// Dir/Name; Dir/skip-Name excuses it for SkipWindow.
type Requirement struct {
	Name       string
	Window     time.Duration
	SkipWindow time.Duration
}

// Markers configures the ladder check. Zero windows fall back to 30m (try)
// and 12h (skip); a nil Exempt falls back to the built-in exempt list.
type Markers struct {
	Dir      string
	Now      time.Time
	Required []Requirement
	Exempt   []string
}

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

func (m Markers) satisfied(r Requirement) bool {
	return m.fresh(r.Name, orDefault(r.Window, 30*time.Minute)) ||
		m.fresh("skip-"+r.Name, orDefault(r.SkipWindow, 12*time.Hour))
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
	if runtime.GOOS == "windows" {
		if d, err := demibase.Find("quartermaster"); err == nil && d.Cache != "" {
			return filepath.Join(d.Cache, "ladder")
		}
	}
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
	d, _ := LadderDecide(in, m)
	return d
}

// LadderDecide is LadderCheck that also reports a bypass: the spawn was
// allowed only because a required tier was excused by its skip marker, not
// because it was tried. Exempt agents are never a bypass.
func LadderDecide(in Input, m Markers) (d *Decision, bypassed bool) {
	if in.ToolInput != nil {
		if st, ok := in.ToolInput["subagent_type"].(string); ok && m.exempt(st) {
			return nil, false
		}
	}
	var status []string
	ok := true
	for _, r := range m.Required {
		n := 0
		if m.satisfied(r) {
			n = 1
			if !m.fresh(r.Name, orDefault(r.Window, 30*time.Minute)) {
				bypassed = true
			}
		} else {
			ok = false
		}
		status = append(status, fmt.Sprintf("%s=%d", r.Name, n))
	}
	if ok {
		return nil, bypassed
	}
	reason := fmt.Sprintf(
		"Ladder check [ladder-required] (%s). Claude tokens are the last resort. Actually run each required tier with 0 above on this task or a slice of it (no secrets/personal data/genuinely private-repo code to public-only backends), then re-spawn. Typing a reason does not unlock this; only a real recent run does. If a tier fails or is rate-limited, that still counts as tried.",
		strings.Join(status, ", "))
	return &Decision{Rule: "ladder-required", Reason: reason}, false
}
