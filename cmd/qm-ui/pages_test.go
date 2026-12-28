package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
)

func TestRestoreText(t *testing.T) {
	for _, tc := range []struct{ name, orig, edited, want string }{
		{"untouched tabs", "a\n\tb\n", "a\n    b\n", "a\n\tb\n"},
		{"new line follows tabs", "\ta\n", "    a\n        c\n", "\ta\n\t\tc\n"},
		{"spaces stay", "    a\n", "    a\n    b\n", "    a\n    b\n"},
		{"crlf", "a\r\nb\r\n", "a\nc\n", "a\r\nc\r\n"},
	} {
		if got := restoreText(tc.orig, tc.edited); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDescribeHook(t *testing.T) {
	for _, tc := range []struct{ command, name string }{
		{"/usr/bin/qm hook pretool-agent", "pretool-agent"},
		{`"C:/bin/qm.exe" hook go-fmt`, "go-fmt"},
		{"notify-send done", "notify-send"},
		{"", "Stop command"},
	} {
		h := describeHook("Stop", "", tc.command)
		if h.Name != tc.name || h.Does == "" || h.When == "" {
			t.Errorf("%q: got %+v", tc.command, h)
		}
	}
}

// TestPages drives the window over a temp config: every page draws, looking
// changes nothing, and tiers and files can be edited. Set SHOTS to a directory
// to keep a picture of each page.
func TestPages(t *testing.T) {
	d := t.TempDir()
	claude := filepath.Join(d, "claude")
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(claude+"/settings.json", `{"hooks":{"PreToolUse":[{"matcher":"Agent","hooks":[{"type":"command","command":"/usr/bin/qm hook pretool-agent"}]}],"Stop":[{"hooks":[{"type":"command","command":"notify-send done"}]}]}}`)
	skill := claude + "/skills/demo/SKILL.md"
	write(skill, "---\nname: demo\ndescription: A demo skill\n---\n\n\tindented\n")
	now := time.Now().Unix()
	write(d+"/log.jsonl", fmt.Sprintf(`{"ts":%d,"tier":"local","tin":1200,"tout":300}
{"ts":%d,"tier":"local","ok":false}
{"ts":%d,"tier":"claude-sub","tin":5000,"tout":800}
`, now, now, now))
	for k, v := range map[string]string{
		"QM_CLAUDE_DIR": claude, "QM_POLICY": d + "/ladder.toml", "QM_LOG": d + "/log.jsonl",
		"XDG_STATE_HOME": d + "/state", "XDG_CONFIG_HOME": d + "/config",
	} {
		t.Setenv(k, v)
	}

	w := &window{}
	w.init()
	s := ui.NewSim(ui.Config{Root: w, Borderless: true}, 1200, 780)
	defer s.Close()
	w.app = s.App()
	w.reload()
	shot := func(name string) {
		s.Frame()
		s.Frame()
		if out := os.Getenv("SHOTS"); out != "" {
			if err := s.PNG(filepath.Join(out, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range w.tabs.Titles {
		w.tabs.Select(i)
		shot(fmt.Sprintf("tab-%02d", i))
	}
	if w.doc == nil || w.doc.Dirty {
		t.Fatalf("looking at the pages must not edit the ladder: %+v", w.doc)
	}
	if ok, failed, _ := totals(w.tiers); ok != 2 || failed != 1 {
		t.Errorf("totals = %d ok, %d failed", ok, failed)
	}

	w.tabs.Select(tabTiers)
	n := len(w.doc.P.Tiers)
	w.addTier()
	s.Frame()
	s.Type("extra")
	s.Key(ui.KeyReturn)
	s.Frame()
	if len(w.doc.P.Tiers) != n+1 || w.doc.P.Tiers[n].Name != "extra" {
		t.Fatalf("add tier: %+v", w.doc.P.Tiers)
	}
	shot("tier-added")

	w.tabs.Select(front)
	w.open(0, 0)
	shot("hook-dialog")
	s.Key(ui.KeyEscape)

	for i, k := range kinds {
		if k.title != "Skills" {
			continue
		}
		w.tabs.Select(front + i)
		w.open(i, 0)
	}
	shot("skill-editor")
	s.Type("x")
	s.Key(ui.KeyS, "ctrl")
	s.Frame()
	got, err := os.ReadFile(skill)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\nname: demo\ndescription: A demo skill\n---\n\n\tindented\n"; string(got) == want {
		t.Error("save did not change the file")
	} else if len(got) != len(want)+1 {
		t.Errorf("save changed more than the typed rune: %q", got)
	}
}
