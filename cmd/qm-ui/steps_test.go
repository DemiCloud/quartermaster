package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/policy"
)

func TestStepOf(t *testing.T) {
	p := policy.Policy{
		Tiers: []policy.Tier{{Name: "local", Backends: []string{"box"}}, {Name: "free", Backends: []string{"gemini", "workers"}}, {Name: "haiku", Backends: []string{"claude-haiku"}}},
		Backends: []policy.Backend{
			{Name: "box", Class: "ollama", Model: "small"}, {Name: "gemini", Class: "openai", Model: "flash"},
			{Name: "workers", Class: "cloudflare", Model: "oss"}, {Name: "claude-haiku", Class: "claude", Model: "haiku"},
		},
	}
	for _, c := range []struct{ tier, model, want string }{
		{"local", "anything", "local"},
		{"gemini", "older-flash", "free"},
		{"cloudflare", "other-model", "free"},
		{"claude-sub", "haiku", "haiku"},
		{"claude-sub", "web-fetch", otherStep},
		{"kaggle", "", otherStep},
	} {
		if got := stepOf(dlog.Event{Tier: c.tier, Model: c.model}, p); got != c.want {
			t.Errorf("stepOf(%s, %s) = %s, want %s", c.tier, c.model, got, c.want)
		}
	}
}

func TestSaveAsYouGoAndZoom(t *testing.T) {
	d := t.TempDir()
	now := time.Now().Unix()
	log := fmt.Sprintf("{\"ts\":%d,\"tier\":\"local\",\"model\":\"a\"}\n{\"ts\":%d,\"tier\":\"local\",\"model\":\"b\",\"ok\":false}\n", now, now)
	if err := os.WriteFile(filepath.Join(d, "log.jsonl"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	ladder := filepath.Join(d, "ladder.toml")
	for k, v := range map[string]string{"QM_CLAUDE_DIR": d, "QM_POLICY": ladder, "QM_LOG": filepath.Join(d, "log.jsonl"), "XDG_STATE_HOME": d, "XDG_CONFIG_HOME": d} {
		t.Setenv(k, v)
	}
	w := &window{}
	w.init()
	s := ui.NewSim(ui.Config{Root: w, Borderless: true}, 1200, 780)
	defer s.Close()
	w.app = s.App()
	w.reload()
	s.Frame()

	onDisk := func() []string {
		got, err := loadLadder(ladder)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, t := range got.P.Tiers {
			names = append(names, t.Name)
		}
		return names
	}
	first := w.doc.P.Tiers[0].Name
	w.ed.tiers.OnMove(0, 1)
	if w.doc.Dirty || onDisk()[1] != first {
		t.Fatalf("a move must be written at once: %v, dirty %v", onDisk(), w.doc.Dirty)
	}

	// An empty tier cannot be written; it waits, and says why.
	n := len(onDisk())
	if err := w.doc.addTier("extra"); err != nil {
		t.Fatal(err)
	}
	w.commit()
	if !w.doc.Dirty || w.saveErr == "" || len(onDisk()) != n {
		t.Fatalf("draft: dirty %v, error %q, file %v", w.doc.Dirty, w.saveErr, onDisk())
	}
	if err := w.doc.putBackend(-1, policy.Backend{Name: "more", Class: "claude", Model: "haiku"}); err != nil {
		t.Fatal(err)
	}
	w.doc.assign(n, "more")
	w.commit()
	if w.doc.Dirty || w.saveErr != "" || !slices.Contains(onDisk(), "extra") {
		t.Fatalf("after assign: dirty %v, error %q, file %v", w.doc.Dirty, w.saveErr, onDisk())
	}

	// A file edited elsewhere wins over the window.
	f, err := os.OpenFile(ladder, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n# edited elsewhere\n")
	f.Close()
	w.ed.tiers.OnMove(0, 1)
	if w.doc.Dirty || w.doc.P.Tiers[1].Name != first {
		t.Fatalf("must reload the file: %+v", w.doc.P.Tiers)
	}
	s.Key(ui.KeyEscape)

	// A rung of the ladder opens its tier.
	w.show(tabOverview)
	s.Frame()
	if err := s.ClickText("2. " + first); err != nil {
		t.Fatal(err)
	}
	s.Frame()
	if w.tabs.Selected != tabTiers || w.selTier() != 1 {
		t.Fatalf("rung: tab %d, tier %d", w.tabs.Selected, w.selTier())
	}

	today := w.charts.daily.Categories[days-1]
	w.show(tabOverview)
	s.Frame()
	w.charts.daily.OnClick(days-1, 0)
	s.Frame()
	if len(w.charts.zoom.Categories) != 2 {
		t.Fatalf("day %s: %v", today, w.charts.zoom.Categories)
	}
	if out := os.Getenv("SHOTS"); out != "" {
		if err := s.PNG(filepath.Join(out, "zoom.png")); err != nil {
			t.Fatal(err)
		}
	}
	// The day is a dialog over the page, which stays as it was.
	if _, ok := s.Find(today); !ok {
		t.Fatal("no dialog for the day")
	}
	if err := s.ClickText("Close"); err != nil {
		t.Fatal(err)
	}
	if w.tabs.Selected != tabOverview {
		t.Fatal("closing the day left the Overview")
	}
}

func TestLadderSteps(t *testing.T) {
	p := policy.Policy{
		Backends: []policy.Backend{{Name: "box", Class: "ollama"}, {Name: "h", Class: "claude"}, {Name: "s", Class: "claude"}},
	}
	tier := func(name string, backends ...string) policy.Tier { return policy.Tier{Name: name, Backends: backends} }
	for _, tc := range []struct {
		tiers []policy.Tier
		want  []string
	}{
		{[]policy.Tier{tier("local", "box"), tier("haiku", "h"), tier("sonnet", "s")}, []string{"local", "claude"}},
		{[]policy.Tier{tier("haiku", "h"), tier("local", "box"), tier("sonnet", "s")}, []string{"haiku", "local", "sonnet"}},
		{[]policy.Tier{tier("mixed", "box", "h"), tier("sonnet", "s")}, []string{"mixed", "sonnet"}},
		{[]policy.Tier{tier("claude", "box"), tier("haiku", "h"), tier("sonnet", "s")}, []string{"claude", "haiku", "sonnet"}},
		{[]policy.Tier{tier("new"), tier("empty")}, []string{"new", "empty"}},
	} {
		p.Tiers = tc.tiers
		var got []string
		for _, s := range ladderSteps(p) {
			got = append(got, s.name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("ladderSteps(%v) = %q, want %q", tc.tiers, got, tc.want)
		}
	}
}
