package hook

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func goRepo(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	dir := t.TempDir()
	writeGo(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n")
	writeGo(t, dir, "a/a.go", "package a\n\nfunc One() int { return 1 }\n")
	for _, args := range [][]string{
		{"init", "-q"}, {"add", "."},
		{"-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "-qm", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func writeGo(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGoCheckStop(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(t *testing.T, dir string)
		active bool
		block  string // substring expected in a block reason; "" means no block
	}{
		{name: "no changes", edit: func(*testing.T, string) {}},
		{name: "good change", edit: func(t *testing.T, d string) {
			writeGo(t, d, "a/a.go", "package a\n\nfunc One() int { return 1 }\nfunc Two() int { return 2 }\n")
		}},
		{name: "vet failure", edit: func(t *testing.T, d string) {
			writeGo(t, d, "a/a.go", "package a\n\nimport \"fmt\"\n\nfunc One() int { fmt.Printf(\"%d\"); return 1 }\n")
		}, block: "go vet"},
		{name: "failing test", edit: func(t *testing.T, d string) {
			writeGo(t, d, "a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) { t.Fatal(\"boom\") }\n")
		}, block: "boom"},
		{name: "stop hook active", active: true, edit: func(t *testing.T, d string) {
			writeGo(t, d, "a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) { t.Fatal(\"boom\") }\n")
		}},
		{name: "non-go change", edit: func(t *testing.T, d string) { writeGo(t, d, "README.md", "x") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := goRepo(t)
			tc.edit(t, dir)
			in := Input{CWD: dir, SessionID: "s1", StopHookActive: tc.active}
			got := string(GoCheckStop(in, GoCheck{StateDir: t.TempDir()}))
			if tc.block == "" {
				if got != "" {
					t.Fatalf("want no output, got %s", got)
				}
				return
			}
			if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, tc.block) {
				t.Fatalf("want block containing %q, got %s", tc.block, got)
			}
		})
	}
}

func TestGoCheckPassIsRemembered(t *testing.T) {
	dir := goRepo(t)
	state := t.TempDir()
	writeGo(t, dir, "a/a.go", "package a\n\nfunc One() int { return 1 }\nfunc Two() int { return 2 }\n")
	in := Input{CWD: dir, SessionID: "s1"}
	if out := GoCheckStop(in, GoCheck{StateDir: state}); out != nil {
		t.Fatalf("first run: %s", out)
	}
	if _, err := os.Stat(filepath.Join(state, "gocheck", "s1")); err != nil {
		t.Fatalf("pass not recorded: %v", err)
	}
}

func TestGoFmt(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not installed")
	}
	dir := t.TempDir()
	writeGo(t, dir, "x.go", "package x\n\nfunc  F( ) {}\n")
	writeGo(t, dir, "notes.txt", "func  F( ) {}\n")
	writeGo(t, dir, "bad.go", "package x\nfunc (\n")
	GoFmt(Input{ToolInput: map[string]any{"file_path": filepath.Join(dir, "x.go")}})
	GoFmt(Input{ToolInput: map[string]any{"file_path": filepath.Join(dir, "notes.txt")}})
	GoFmt(Input{ToolInput: map[string]any{"file_path": filepath.Join(dir, "bad.go")}})
	for name, want := range map[string]string{
		"x.go":      "package x\n\nfunc F() {}\n",
		"notes.txt": "func  F( ) {}\n",
		"bad.go":    "package x\nfunc (\n",
	} {
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Errorf("%s = %q, want %q", name, b, want)
		}
	}
}
