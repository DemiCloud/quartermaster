package inventory

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScan(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "skills", "alpha", "SKILL.md"), "x")
	write(t, filepath.Join(d, "skills", "grouped", "beta", "SKILL.md"), "x")
	write(t, filepath.Join(d, "skills", "synced", "uuid", "gamma", "SKILL.md"), "x")
	write(t, filepath.Join(d, "skills", "notaskill", "README.md"), "x")
	write(t, filepath.Join(d, "agents", "scout.md"), "x")
	write(t, filepath.Join(d, "settings.json"), `{
 "enabledPlugins": {"p@m": true, "q@m": false},
 "mcpServers": {"srv": {}, "off": {}},
 "disabledMcpServers": ["off"],
 "permissions": {"deny": ["Skill(beta)", "Agent(scout)"]},
 "hooks": {"PreToolUse": [{"matcher": "Agent", "hooks": [{"command": "qm hook x"}]}]}
}`)
	items, err := Scan(d)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, it := range items {
		got[it.Kind+":"+it.Name] = it.Enabled
	}
	want := map[string]bool{
		"skill:alpha": true, "skill:beta": false, "skill:gamma": true, "agent:scout": false,
		"plugin:p@m": true, "plugin:q@m": false, "mcp:srv": true, "mcp:off": false,
		"hook:PreToolUse": true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %v,%v want %v", k, g, ok, v)
		}
	}
}

func TestScanMissingAndBad(t *testing.T) {
	items, err := Scan(filepath.Join(t.TempDir(), "none"))
	if err != nil || len(items) != 0 {
		t.Fatalf("missing dir: %v %v", items, err)
	}
	d := t.TempDir()
	write(t, filepath.Join(d, "settings.json"), "{bad")
	if _, err := Scan(d); err == nil {
		t.Fatal("bad json must error")
	}
}
