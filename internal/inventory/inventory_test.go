package inventory

import (
	"os"
	"path/filepath"
	"strings"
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
		"hook:PreToolUse": true, "file:settings.json": true,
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

func TestScanFilesAndPaths(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "CLAUDE.md"), "12345")
	write(t, filepath.Join(d, "keybindings.json"), "{}")
	write(t, filepath.Join(d, "rules", "a.md"), "x")
	write(t, filepath.Join(d, "rules", "a.txt"), "x")
	write(t, filepath.Join(d, "commands", "g", "b.md"), "x")
	write(t, filepath.Join(d, "commands", "g", "h", "i", "j", "deep.md"), "x")
	write(t, filepath.Join(d, "skills", "alpha", "SKILL.md"), "x")
	write(t, filepath.Join(d, "agents", "scout.md"), "x")
	items, err := Scan(d)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Kind+":"+it.Name] = it
	}
	for _, k := range []string{"file:CLAUDE.md", "file:keybindings.json", "file:rules/a.md", "file:commands/g/b.md"} {
		it, ok := got[k]
		if !ok || !it.Enabled || it.Source != "user" || !filepath.IsAbs(it.Path) {
			t.Errorf("%s: %+v %v", k, it, ok)
		}
	}
	if got["file:CLAUDE.md"].Detail != "5" {
		t.Errorf("size = %q", got["file:CLAUDE.md"].Detail)
	}
	for _, k := range []string{"file:rules/a.txt", "file:commands/g/h/i/j/deep.md", "file:settings.json"} {
		if _, ok := got[k]; ok {
			t.Errorf("unexpected %s", k)
		}
	}
	if p := got["skill:alpha"].Path; p != filepath.Join(d, "skills", "alpha", "SKILL.md") {
		t.Errorf("skill path %q", p)
	}
	if p := got["agent:scout"].Path; p != filepath.Join(d, "agents", "scout.md") {
		t.Errorf("agent path %q", p)
	}
}

func TestReadFile(t *testing.T) {
	d := t.TempDir()
	out := t.TempDir()
	write(t, filepath.Join(d, "CLAUDE.md"), "hello")
	write(t, filepath.Join(out, "secret"), "nope")
	write(t, filepath.Join(d, "big.md"), strings.Repeat("a", MaxFileSize+1))
	_ = os.Symlink(filepath.Join(out, "secret"), filepath.Join(d, "link.md"))
	tests := []struct {
		name, path, want string
		wantErr          bool
	}{
		{"inside", filepath.Join(d, "CLAUDE.md"), "hello", false},
		{"dotdot", filepath.Join(d, "..", filepath.Base(out), "secret"), "", true},
		{"outside", filepath.Join(out, "secret"), "", true},
		{"symlink escape", filepath.Join(d, "link.md"), "", true},
		{"too big", filepath.Join(d, "big.md"), "", true},
		{"directory", d, "", true},
		{"missing", filepath.Join(d, "none"), "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadFile(d, tc.path)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
