package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatch(t *testing.T) {
	c := Config{Languages: map[string][]string{
		"go":     {"*.go", "go.mod"},
		"python": {"*.py"},
		"docs":   {"docs/*.md"},
	}}
	for path, want := range map[string]string{
		"/a/b/main.go":  "go",
		"/a/go.mod":     "go",
		"x.py":          "python",
		"docs/guide.md": "docs",
		"README.md":     "",
		"main.rs":       "",
	} {
		if got := c.Match(path); got != want {
			t.Errorf("Match(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestSaveLoadText(t *testing.T) {
	dir := t.TempDir()
	if c, err := Load(dir); err != nil || len(c.Languages) != 0 {
		t.Fatalf("missing file: %v %v", c, err)
	}
	c := Config{Languages: map[string][]string{"go": {"*.go"}}}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || got.Match("a.go") != "go" {
		t.Fatalf("round trip: %v %v", got, err)
	}
	if Text(dir, "go") != "" {
		t.Error("text before write")
	}
	if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(dir, "go"), []byte("\n- be brief\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Text(dir, "go"); got != "- be brief" {
		t.Errorf("Text = %q", got)
	}
}

func TestSeen(t *testing.T) {
	state := t.TempDir()
	if Seen(state, "s1", "go") {
		t.Error("first sighting reported seen")
	}
	if !Seen(state, "s1", "go") {
		t.Error("second sighting not seen")
	}
	if Seen(state, "s1", "python") {
		t.Error("other language reported seen")
	}
	if Seen(state, "s2", "go") {
		t.Error("other session reported seen")
	}
	if !Seen(state, "../x", "go") || !Seen(state, "", "go") {
		t.Error("bad session id must count as seen")
	}
}
