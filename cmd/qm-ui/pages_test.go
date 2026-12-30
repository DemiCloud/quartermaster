package main

import (
	"fmt"
	"github.com/demicloud/quartermaster/internal/policy"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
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
	write(d+"/log.jsonl", fmt.Sprintf(`{"ts":%[1]d,"tier":"local","tin":1200,"tout":300,"id":"a","sup":"opus"}
{"ts":%[1]d,"tier":"local","ok":false,"id":"b","sup":"opus"}
{"ts":%[1]d,"tier":"claude-sub","tin":5000,"tout":800,"id":"c"}
{"ts":%[1]d,"id":"a","outcome":"accepted"}
{"ts":%[1]d,"hook":"permission-denied","verdict":"auto_denied","rule":"Destructive or Unwanted Actions","tool":"Bash"}
{"ts":%[1]d,"hook":"permission-denied","verdict":"auto_denied","rule":"Destructive or Unwanted Actions","tool":"Edit"}
{"ts":%[1]d,"hook":"permission-denied","verdict":"auto_denied","rule":"no verdict","tool":"Bash"}
`, now))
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
	for i := range len(w.tabs.Titles) + len(w.config.Titles) - 1 + len(w.history.Titles) - 1 {
		w.show(i)
		if w.page() != i {
			t.Fatalf("show(%d) is on page %d", i, w.page())
		}
		shot(fmt.Sprintf("tab-%02d", i))
	}
	if w.doc == nil || w.doc.Dirty {
		t.Fatalf("looking at the pages must not edit the ladder: %+v", w.doc)
	}
	if ok, failed, _ := totals(w.tiers); ok != 2 || failed != 1 {
		t.Errorf("totals = %d ok, %d failed", ok, failed)
	}

	// Overview has no sub-tabs; History and Config have their own tab bars.
	w.show(tabOverview)
	if w.subTabs() != nil {
		t.Fatal("Overview has sub-tabs")
	}
	w.tabs.Select(tabHistory)
	s.Frame()
	if err := s.ClickText("Supervisors"); err != nil {
		t.Fatal(err)
	}
	if w.page() != front+len(kinds)+1 {
		t.Fatalf("click on a History sub-tab: page %d", w.page())
	}

	w.tabs.Select(tabTiers)
	n := len(w.doc.P.Tiers)
	// "+" makes a blank row to type the name into; Escape drops it.
	add := func(label string) {
		t.Helper()
		if err := s.Invoke(ui.RoleButton, label); err != nil {
			t.Fatal(err)
		}
		s.Frame()
	}
	add("Add tier")
	shot("tier-naming")
	s.Key(ui.KeyEscape)
	s.Frame()
	if len(w.doc.P.Tiers) != n || len(w.ed.tiers.Items) != n {
		t.Fatalf("Escape must drop the new row: %v", w.ed.tiers.Items)
	}
	add("Add tier")
	s.Type("extra")
	s.Key(ui.KeyReturn)
	s.Frame()
	if len(w.doc.P.Tiers) != n+1 || w.doc.P.Tiers[n].Name != "extra" {
		t.Fatalf("add tier: %+v", w.doc.P.Tiers)
	}
	shot("tier-added")

	// The lists: Alt+Up reorders, the X removes (tiers ask first).
	row := fmt.Sprintf("%d. extra  (empty)", n+1)
	if err := s.ClickText(row); err != nil {
		t.Fatal(err)
	}
	s.Key(ui.KeyUp, "alt")
	s.Frame()
	if w.doc.P.Tiers[n-1].Name != "extra" || w.ed.tiers.Selected != n-1 {
		t.Fatalf("move tier up: selected %d, %+v", w.ed.tiers.Selected, w.doc.P.Tiers)
	}
	if err := s.Invoke(ui.RoleButton, fmt.Sprintf("Remove %d. extra  (empty)", n)); err != nil {
		t.Fatal(err)
	}
	s.Frame()
	shot("tier-remove-confirm")
	if len(w.doc.P.Tiers) != n+1 {
		t.Fatal("removing a tier must ask first")
	}
	s.Key(ui.KeyEscape)
	s.Frame()

	w.ed.tiers.Select(0)
	s.Frame()
	first := w.doc.P.Tiers[0]
	if len(first.Backends) == 0 || len(w.ed.members.Items) != len(first.Backends) {
		t.Fatalf("members list: %v for %+v", w.ed.members.Items, first)
	}
	shot("tier-members")
	w.editEndpoint(0, "")
	s.Frame()
	shot("endpoint-dialog")
	s.Key(ui.KeyEscape)
	s.Frame()
	// A Claude endpoint picks its model from a list.
	ci := slices.IndexFunc(w.doc.P.Backends, func(b policy.Backend) bool { return b.Class == "claude" })
	was := w.doc.P.Backends[ci].Model
	w.editEndpoint(ci, "")
	s.Frame()
	var box ui.Node
	for _, n := range s.Nodes() {
		if n.Role == ui.RoleEdit && n.Value == claudeLabel(was) {
			box = n
		}
	}
	s.Click(box.R.X+box.R.W-8, box.R.Y+box.R.H/2) // the arrow
	shot("claude-model-list")
	if err := s.ClickText("claude-sonnet-5-5"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickText("OK"); err != nil {
		t.Fatal(err)
	}
	s.Frame()
	if got := w.doc.P.Backends[ci].Model; got != "claude-sonnet-5-5" {
		t.Fatalf("model after picking: %q", got)
	}
	w.doc.P.Backends[ci].Model = was
	w.doc.Dirty = true
	w.commit()
	s.Frame()
	// The X returns an endpoint to Unassigned; dragging it back assigns it.
	before := len(first.Backends)
	name := first.Backends[0]
	if err := s.Invoke(ui.RoleButton, "Remove "+w.ed.members.Items[0]); err != nil {
		t.Fatal(err)
	}
	s.Frame()
	if len(w.doc.P.Tiers[0].Backends) != before-1 || !slices.Contains(w.doc.unassigned(), name) {
		t.Fatalf("the X must take the endpoint out of the tier: %+v", w.doc.P.Tiers[0])
	}
	shot("unassigned")
	drag := func(row string, x, y int32) {
		t.Helper()
		seen, ok := s.Find(row)
		if !ok {
			t.Fatalf("no row %q", row)
		}
		s.Drag(seen.Rect.X+2, seen.Rect.Y+2, x, y)
		s.Frame()
	}
	// Right of the tier's heading, below its options: the endpoint list.
	required, ok := s.Find("Algorithm")
	if !ok {
		t.Fatal("no tier options")
	}
	drag(name, required.Rect.X+20, required.Rect.Y+100)
	if !slices.Contains(w.doc.P.Tiers[0].Backends, name) || len(w.doc.unassigned()) != 0 {
		t.Fatalf("drag must assign %s: %+v, unassigned %v", name, w.doc.P.Tiers[0], w.doc.unassigned())
	}

	// Dragging it out again returns it to Unassigned.
	heading, ok := s.Find("Unassigned")
	if !ok {
		t.Fatal("no Unassigned heading")
	}
	drag(name, heading.Rect.X+40, heading.Rect.Y+60)
	if !slices.Contains(w.doc.unassigned(), name) {
		t.Fatalf("drag out must unassign %s: %+v", name, w.doc.P.Tiers[0])
	}
	drag(name, required.Rect.X+20, required.Rect.Y+100)

	// The pencil renames in place.
	if err := s.Invoke(ui.RoleButton, "Edit "+w.ed.tiers.Items[0]); err != nil {
		t.Fatal(err)
	}
	s.Frame()
	for range w.doc.P.Tiers[0].Name {
		s.Key(ui.KeyBackspace)
	}
	s.Key(ui.KeyDelete)
	s.Type("first")
	s.Key(ui.KeyReturn)
	s.Frame()
	if w.doc.P.Tiers[0].Name != "first" {
		t.Fatalf("rename tier: %q", w.doc.P.Tiers[0].Name)
	}

	// Naming a new endpoint opens its dialog with the name filled in.
	add("New endpoint")
	s.Type("bob-gpu")
	s.Key(ui.KeyReturn)
	s.Frame()
	s.Frame()
	if _, ok := s.Find("bob-gpu"); !ok {
		t.Fatal("no dialog for the new endpoint")
	}
	shot("endpoint-new")
	s.Key(ui.KeyEscape)
	s.Frame()

	// The same for the Config tab.
	w.show(front)
	s.Frame()
	if err := s.ClickText("Plugins"); err != nil {
		t.Fatal(err)
	}
	if w.page() != front+1 {
		t.Fatalf("click on a sub-tab: page %d", w.page())
	}

	w.show(front)
	w.open(0, 0)
	shot("hook-dialog")
	s.Key(ui.KeyEscape)

	for i, k := range kinds {
		if k.title != "Skills" {
			continue
		}
		w.show(front + i)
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

func TestAddClaude(t *testing.T) {
	d := &ladderDoc{P: policy.Default()}
	if d.canAddClaude() {
		t.Fatal("the default ladder has Claude tiers already")
	}
	d.P.Tiers = d.P.Tiers[:2]
	d.P.Backends = d.P.Backends[:5] // claude-haiku defined, claude-sonnet not
	if !d.canAddClaude() {
		t.Fatal("no Claude tier, but none offered")
	}
	d.addClaude()
	got := d.P.Tiers[len(d.P.Tiers)-1]
	if got.Name != "claude" || !slices.Equal(got.Backends, []string{"claude-haiku", "claude-sonnet", "claude-opus"}) {
		t.Fatalf("tier: %+v", got)
	}
	if err := d.P.Validate(); err != nil || d.canAddClaude() {
		t.Fatalf("after adding: %v", err)
	}
}

func TestDailyCalls(t *testing.T) {
	now := time.Date(2026, 3, 20, 15, 0, 0, 0, time.UTC)
	ev := []dlog.Event{
		{TS: now.Unix(), Tier: "local"},
		{TS: firstDay(now).Unix(), Tier: "local"},
		{TS: firstDay(now).Unix() - 1, Tier: "local"},
		{TS: now.Unix(), Tier: "free", Skipped: "no key"},
	}
	labels, by := dailyCalls(ev, now)
	if len(labels) != days || labels[0] != "03-07" || labels[days-1] != "03-20" {
		t.Fatalf("labels: %v", labels)
	}
	if v := by["local"]; len(by) != 1 || v[0] != 1 || v[days-1] != 1 {
		t.Errorf("calls: %v", by)
	}
}

func TestClaudeCombo(t *testing.T) {
	for _, tc := range []struct{ model, shown string }{
		{"haiku", "haiku · latest"},
		{"claude-opus-5-5", "claude-opus-5-5"},
		{"my-model", "my-model"},
		{"", ""},
	} {
		if got := claudeCombo(tc.model).Text(); got != tc.shown {
			t.Errorf("claudeCombo(%q) shows %q, want %q", tc.model, got, tc.shown)
		}
	}
}
