package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `{
  "model": "opusplan",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Agent",
        "hooks": [
          {
            "type": "command",
            "command": "~/.claude/hooks/ladder-check.py"
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "~/.claude/hooks/prefer-builtin-tools.py"
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Agent|Bash",
        "hooks": [
          {
            "type": "command",
            "command": "~/.claude/hooks/delegation-log.py"
          }
        ]
      }
    ]
  },
  "theme": "dark"
}
`

var ops = []Op{
	{Event: "PreToolUse", Matcher: "Agent", Command: "qm hook pretool-agent"},
	{Event: "PostToolUse", Matcher: "Agent|Bash", Command: "qm hook posttool"},
	{Event: "SubagentStop", Matcher: "", Command: "qm hook subagent-stop"},
}

var t0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func setup(t *testing.T, content string) (settings, state string) {
	t.Helper()
	dir := t.TempDir()
	settings = filepath.Join(dir, "settings.json")
	state = filepath.Join(dir, "state")
	if err := os.WriteFile(settings, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallUninstallRoundTrip(t *testing.T) {
	settings, state := setup(t, sample)
	res, err := Install(settings, state, ops, t0, false)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, settings)
	if got == sample || got != string(res.New) {
		t.Fatal("settings not rewritten as reported")
	}
	for _, want := range []string{"qm hook pretool-agent", "qm hook posttool", "SubagentStop"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if !strings.Contains(got, "ladder-check.py") || !strings.Contains(got, "delegation-log.py") {
		t.Fatal("foreign hooks must be left alone")
	}
	if !strings.Contains(got, "prefer-builtin-tools.py") {
		t.Fatal("untouched hook lost")
	}
	if _, err := os.Stat(ManifestPath(state)); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(settings, state, false); err != nil {
		t.Fatal(err)
	}
	if after := read(t, settings); after != sample {
		t.Fatalf("round trip not byte-identical:\n%s", after)
	}
	if _, err := os.Stat(ManifestPath(state)); !os.IsNotExist(err) {
		t.Fatal("manifest should be removed")
	}
}

func TestBackupIsOriginal(t *testing.T) {
	settings, state := setup(t, sample)
	if _, err := Install(settings, state, ops, t0, false); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(state)
	if err != nil || m == nil {
		t.Fatal(err)
	}
	if read(t, m.Backup) != sample {
		t.Fatal("backup differs from original")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	settings, state := setup(t, sample)
	res, err := Install(settings, state, ops, t0, true)
	if err != nil || len(res.Changes) != 3 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if read(t, settings) != sample {
		t.Fatal("dry run modified settings")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("dry run created state")
	}
}

func TestUninstallLeavesUserModifiedHook(t *testing.T) {
	settings, state := setup(t, sample)
	if _, err := Install(settings, state, ops, t0, false); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(read(t, settings), `"command": "qm hook posttool"`, `"command": "qm hook posttool",
            "timeout": 5`, 1)
	if err := os.WriteFile(settings, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	fs, err := Doctor(settings, state)
	if err != nil {
		t.Fatal(err)
	}
	st := map[string]string{}
	for _, f := range fs {
		st[f.Entry.Command] = f.Status
	}
	if st["qm hook posttool"] != "modified" || st["qm hook pretool-agent"] != "ok" {
		t.Fatalf("doctor = %v", st)
	}
	res, err := Uninstall(settings, state, false)
	if err != nil {
		t.Fatal(err)
	}
	after := read(t, settings)
	if !strings.Contains(after, "qm hook posttool") || !strings.Contains(after, `"timeout": 5`) {
		t.Fatalf("user-modified hook was removed:\n%s", after)
	}
	if !strings.Contains(after, "ladder-check.py") || strings.Contains(after, "pretool-agent") {
		t.Fatalf("unmodified entry not restored:\n%s", after)
	}
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "modified") {
		t.Fatalf("notes = %v", res.Notes)
	}
}

func TestUninstallHandlesMissingEntry(t *testing.T) {
	settings, state := setup(t, sample)
	if _, err := Install(settings, state, ops, t0, false); err != nil {
		t.Fatal(err)
	}
	// The user deleted the SubagentStop hook by hand.
	cleaned := strings.Replace(read(t, settings), `,
    "SubagentStop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "qm hook subagent-stop"
          }
        ]
      }
    ]`, "", 1)
	if cleaned == read(t, settings) {
		t.Fatal("test edit did not apply")
	}
	if err := os.WriteFile(settings, []byte(cleaned), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(settings, state, false); err != nil {
		t.Fatal(err)
	}
	if read(t, settings) != sample {
		t.Fatalf("not restored:\n%s", read(t, settings))
	}
}

func TestInstallTwiceRefused(t *testing.T) {
	settings, state := setup(t, sample)
	if _, err := Install(settings, state, ops, t0, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(settings, state, ops, t0, false); err == nil {
		t.Fatal("second install should be refused")
	}
}

func TestInstallRefusesForeignDuplicate(t *testing.T) {
	settings, state := setup(t, sample)
	dup := []Op{{Event: "PreToolUse", Matcher: "Bash", Command: "~/.claude/hooks/prefer-builtin-tools.py"}}
	if _, err := Install(settings, state, dup, t0, false); err == nil {
		t.Fatal("should refuse a command that already exists")
	}
	if read(t, settings) != sample {
		t.Fatal("settings changed on refusal")
	}
}

func TestInstallWithoutHooksKey(t *testing.T) {
	const bare = "{\n  \"theme\": \"dark\"\n}\n"
	settings, state := setup(t, bare)
	if _, err := Install(settings, state, ops[:1], t0, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(settings, state, false); err != nil {
		t.Fatal(err)
	}
	// "hooks" itself stays (empty); the rest must be intact.
	got := read(t, settings)
	if !strings.Contains(got, `"theme": "dark"`) || strings.Contains(got, "qm hook") {
		t.Fatalf("unexpected:\n%s", got)
	}
}

// TestRealSettingsCopy round-trips a copy of the user's real settings when
// QM_TEST_SETTINGS names one; skipped otherwise.
func TestRealSettingsCopy(t *testing.T) {
	src := os.Getenv("QM_TEST_SETTINGS")
	if src == "" {
		t.Skip("QM_TEST_SETTINGS not set")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	settings, state := setup(t, string(b))
	if _, err := Install(settings, state, ops[:2], t0, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(settings, state, false); err != nil {
		t.Fatal(err)
	}
	if read(t, settings) != string(b) {
		t.Fatal("real settings copy not byte-identical after round trip")
	}
}

func TestInstallWindowsPaths(t *testing.T) {
	settings, state := setup(t, sample)
	win := []Op{{Event: "PreToolUse", Matcher: "Bash", Command: `"C:\Users\Alice\bin\qm.exe" hook pretool-bash`}}
	if _, err := Install(settings, state, win, t0, false); err != nil {
		t.Fatal(err)
	}
	got := read(t, settings)
	if !strings.Contains(got, `\"C:\\Users\\Alice\\bin\\qm.exe\" hook pretool-bash`) {
		t.Fatalf("command not JSON-escaped:\n%s", got)
	}
	if _, err := Uninstall(settings, state, false); err != nil {
		t.Fatal(err)
	}
	if after := read(t, settings); after != sample {
		t.Fatalf("round trip not byte-identical:\n%s", after)
	}
}
