package install

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func isWindows() bool { return runtime.GOOS == "windows" }

func TestDisableEnableHookRoundTrip(t *testing.T) {
	tests := []struct {
		name                    string
		event, matcher, command string
		goneEvent               bool // event key disappears after disable
	}{
		{"only hook in group, group dropped", "PreToolUse", "Agent", "~/.claude/hooks/ladder-check.py", false},
		{"sole group of event, event dropped", "PostToolUse", "Agent|Bash", "~/.claude/hooks/delegation-log.py", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sp, state := setup(t, sample)
			if err := DisableHook(sp, state, tc.event, tc.matcher, tc.command, t0); err != nil {
				t.Fatal(err)
			}
			got := read(t, sp)
			if strings.Contains(got, tc.command) {
				t.Fatalf("hook still present:\n%s", got)
			}
			if !strings.Contains(got, "prefer-builtin-tools.py") || !strings.Contains(got, `"theme": "dark"`) {
				t.Fatalf("other content lost:\n%s", got)
			}
			if gone := !strings.Contains(got, `"`+tc.event+`"`); gone != tc.goneEvent {
				t.Fatalf("event dropped = %v, want %v", gone, tc.goneEvent)
			}
			st, err := DisabledHooks(state)
			if err != nil || len(st) != 1 {
				t.Fatalf("stash = %v, %v", st, err)
			}
			if st[0].Event != tc.event || st[0].Matcher != tc.matcher || st[0].Command != tc.command || st[0].DisabledAt == "" {
				t.Fatalf("stash entry %+v", st[0])
			}
			if !isWindows() {
				if fi, _ := os.Stat(DisabledHooksPath(state)); fi.Mode().Perm() != 0o600 {
					t.Fatalf("stash mode %v", fi.Mode())
				}
			}
			// disabling again is a no-op
			if err := DisableHook(sp, state, tc.event, tc.matcher, tc.command, t0); err != nil {
				t.Fatal(err)
			}
			if st, _ := DisabledHooks(state); len(st) != 1 {
				t.Fatalf("stash grew: %v", st)
			}
			if err := EnableHook(sp, state, tc.event, tc.matcher, tc.command, t0); err != nil {
				t.Fatal(err)
			}
			after := read(t, sp)
			if !strings.Contains(after, tc.command) {
				t.Fatalf("hook not restored:\n%s", after)
			}
			if st, _ := DisabledHooks(state); len(st) != 0 {
				t.Fatalf("stash not emptied: %v", st)
			}
			if tc.goneEvent {
				// event restored at end of hooks object, content otherwise equal
				if len(after) != len(sample) {
					t.Fatalf("restored settings differ in size:\n%s", after)
				}
			} else if after != sample {
				// group re-created at the end of the event array
				if !strings.Contains(after, `"matcher": "Agent"`) {
					t.Fatalf("group not restored:\n%s", after)
				}
			}
		})
	}
}

func TestEnableHookAppendsToExistingGroupAndKeepsFields(t *testing.T) {
	const src = `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {"type": "command", "command": "a", "timeout": 5},
          {"type": "command", "command": "b"}
        ]
      }
    ]
  }
}
`
	sp, state := setup(t, src)
	if err := DisableHook(sp, state, "PreToolUse", "Bash", "a", t0); err != nil {
		t.Fatal(err)
	}
	mid := read(t, sp)
	if !strings.Contains(mid, `"command": "b"`) || strings.Contains(mid, `"a"`) || !strings.Contains(mid, `"matcher": "Bash"`) {
		t.Fatalf("group should remain with b:\n%s", mid)
	}
	if err := EnableHook(sp, state, "PreToolUse", "Bash", "a", t0); err != nil {
		t.Fatal(err)
	}
	got := read(t, sp)
	if strings.Count(got, `"matcher"`) != 1 {
		t.Fatalf("should reuse group:\n%s", got)
	}
	if !strings.Contains(got, `"timeout": 5`) {
		t.Fatalf("extra hook fields lost:\n%s", got)
	}
	if strings.Index(got, `"command": "b"`) > strings.Index(got, `"command": "a"`) {
		t.Fatalf("restored hook should be appended:\n%s", got)
	}
}

func TestEnableDisableHookErrors(t *testing.T) {
	sp, state := setup(t, sample)
	tests := []struct {
		name string
		do   func() error
	}{
		{"disable unknown", func() error { return DisableHook(sp, state, "PreToolUse", "Agent", "nope", t0) }},
		{"disable wrong matcher", func() error {
			return DisableHook(sp, state, "PreToolUse", "Edit", "~/.claude/hooks/ladder-check.py", t0)
		}},
		{"enable not disabled", func() error { return EnableHook(sp, state, "PreToolUse", "Agent", "x", t0) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.do(); err == nil {
				t.Fatal("want error")
			}
			if read(t, sp) != sample {
				t.Fatal("settings changed on error")
			}
		})
	}
	if st, err := DisabledHooks(state); err != nil || st != nil {
		t.Fatalf("DisabledHooks on empty state = %v, %v", st, err)
	}
}

func TestDisabledHooksBadFile(t *testing.T) {
	_, state := setup(t, sample)
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DisabledHooksPath(state), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DisabledHooks(state); err == nil {
		t.Fatal("want error")
	}
}

func TestDoctorAndUninstallWithDisabledOwnedHook(t *testing.T) {
	sp, state := setup(t, sample)
	if _, err := Install(sp, state, ops, t0, false); err != nil {
		t.Fatal(err)
	}
	if err := DisableHook(sp, state, "PostToolUse", "Agent|Bash", "qm hook posttool", t0); err != nil {
		t.Fatal(err)
	}
	fs, err := Doctor(sp, state)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, f := range fs {
		status[f.Entry.Command] = f.Status
	}
	if status["qm hook posttool"] != "disabled" || status["qm hook pretool-agent"] != "ok" {
		t.Fatalf("doctor = %v", status)
	}
	// dry run leaves the stash alone
	if _, err := Uninstall(sp, state, true); err != nil {
		t.Fatal(err)
	}
	if st, _ := DisabledHooks(state); len(st) != 1 {
		t.Fatalf("dry run touched stash: %v", st)
	}
	res, err := Uninstall(sp, state, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notes) != 0 {
		t.Fatalf("notes = %v", res.Notes)
	}
	if st, _ := DisabledHooks(state); len(st) != 0 {
		t.Fatalf("stash not cleaned: %v", st)
	}
	if got := read(t, sp); strings.Contains(got, "qm hook") {
		t.Fatalf("qm hooks remain:\n%s", got)
	}
}
