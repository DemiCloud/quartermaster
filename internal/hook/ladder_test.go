package hook

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func touch(t *testing.T, path string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestLadderCheck(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		subagent  string
		setup     func(t *testing.T, dir string)
		wantAllow bool
		wantLocal int
		wantFree  int
	}{
		{
			name: "fresh local and free",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "local"), now.Add(-10*time.Minute))
				touch(t, filepath.Join(dir, "free"), now.Add(-10*time.Minute))
			},
			wantAllow: true,
		},
		{
			name: "stale local and free",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "local"), now.Add(-time.Hour))
				touch(t, filepath.Join(dir, "free"), now.Add(-time.Hour))
			},
			wantAllow: false,
			wantLocal: 0,
			wantFree:  0,
		},
		{
			name:      "missing markers",
			wantAllow: false,
			wantLocal: 0,
			wantFree:  0,
		},
		{
			name: "skip-local within 12h",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "skip-local"), now.Add(-2*time.Hour))
				touch(t, filepath.Join(dir, "free"), now.Add(-10*time.Minute))
			},
			wantAllow: true,
		},
		{
			name: "skip-local stale beyond 12h",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "skip-local"), now.Add(-13*time.Hour))
				touch(t, filepath.Join(dir, "free"), now.Add(-10*time.Minute))
			},
			wantAllow: false,
			wantLocal: 0,
			wantFree:  1,
		},
		{
			name:      "exempt web-fetch",
			subagent:  "web-fetch",
			wantAllow: true,
		},
		{
			name:      "exempt claude-code-guide",
			subagent:  "claude-code-guide",
			wantAllow: true,
		},
		{
			name:      "exempt statusline-setup",
			subagent:  "statusline-setup",
			wantAllow: true,
		},
		{
			name: "dir marker with one fresh entry",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "local", "old-run"), now.Add(-2*time.Hour))
				touch(t, filepath.Join(dir, "local", "new-run"), now.Add(-10*time.Minute))
				touch(t, filepath.Join(dir, "free"), now.Add(-10*time.Minute))
			},
			wantAllow: true,
		},
		{
			name: "dir marker all entries stale",
			setup: func(t *testing.T, dir string) {
				touch(t, filepath.Join(dir, "local", "old-run"), now.Add(-2*time.Hour))
				touch(t, filepath.Join(dir, "free"), now.Add(-10*time.Minute))
			},
			wantAllow: false,
			wantLocal: 0,
			wantFree:  1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			in := Input{ToolName: "Agent"}
			if tc.subagent != "" {
				in.ToolInput = map[string]any{"subagent_type": tc.subagent}
			}
			d := LadderCheck(in, Markers{Dir: dir, Now: now, Required: []Requirement{{Name: "local"}, {Name: "free"}}})
			if tc.wantAllow {
				if d != nil {
					t.Fatalf("want allow, got deny: %s", d.Reason)
				}
				return
			}
			if d == nil {
				t.Fatal("want deny, got allow")
			}
			want := "Ladder check [ladder-required] (local=" + strconv.Itoa(tc.wantLocal) + ", free=" + strconv.Itoa(tc.wantFree) + ")."
			if !strings.HasPrefix(d.Reason, want) {
				t.Errorf("reason = %q, want prefix %q", d.Reason, want)
			}
			for _, frag := range []string{
				"Claude tokens are the last resort",
				"run each required tier",
				"that still counts as tried.",
			} {
				if !strings.Contains(d.Reason, frag) {
					t.Errorf("reason missing fragment %q", frag)
				}
			}
		})
	}
}

func TestLadderCheckCustomTiers(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	m := Markers{Dir: dir, Now: now, Required: []Requirement{{Name: "garage", Window: 5 * time.Minute}}}
	in := Input{ToolName: "Agent"}
	d := LadderCheck(in, m)
	if d == nil || !strings.HasPrefix(d.Reason, "Ladder check [ladder-required] (garage=0).") {
		t.Fatalf("want deny naming garage, got %+v", d)
	}
	touch(t, filepath.Join(dir, "garage"), now.Add(-10*time.Minute))
	if LadderCheck(in, m) == nil {
		t.Fatal("marker older than the tier window must deny")
	}
	touch(t, filepath.Join(dir, "garage"), now.Add(-time.Minute))
	if d := LadderCheck(in, m); d != nil {
		t.Fatalf("fresh marker must allow: %s", d.Reason)
	}
	if d := LadderCheck(in, Markers{Dir: dir, Now: now}); d != nil {
		t.Fatalf("no required tiers must allow: %s", d.Reason)
	}
}

func TestLadderDecideBypass(t *testing.T) {
	dir := t.TempDir()
	m := Markers{Dir: dir, Required: []Requirement{{Name: "local"}}}
	in := Input{ToolInput: map[string]any{"subagent_type": "worker"}}
	if d, b := LadderDecide(in, m); d == nil || b {
		t.Fatalf("no marker: want deny, got %v bypass=%v", d, b)
	}
	if err := os.WriteFile(filepath.Join(dir, "skip-local"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if d, b := LadderDecide(in, m); d != nil || !b {
		t.Fatalf("skip marker: want bypass, got %v bypass=%v", d, b)
	}
	if err := os.WriteFile(filepath.Join(dir, "local"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if d, b := LadderDecide(in, m); d != nil || b {
		t.Fatalf("tried: want plain allow, got %v bypass=%v", d, b)
	}
}
