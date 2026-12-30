package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/demicloud/quartermaster/internal/target"
)

// asUNC names a local file the way a WSL target's files are named.
func asUNC(p string) string { return uncPrefix + "test" + strings.ReplaceAll(p, "/", `\`) }

func TestSplitUNC(t *testing.T) {
	for _, c := range []struct {
		in, distro, linux string
		ok                bool
	}{
		{`\\wsl.localhost\Ubuntu\home\alice\.claude`, "Ubuntu", "/home/alice/.claude", true},
		{`\\wsl.localhost\Ubuntu\home\alice/backups/a`, "Ubuntu", "/home/alice/backups/a", true},
		{`C:\Users\alice\ladder.toml`, "", "", false},
		{"/home/alice/ladder.toml", "", "", false},
	} {
		d, l, ok := splitUNC(c.in)
		if ok != c.ok || ok && (d != c.distro || l != c.linux) {
			t.Errorf("splitUNC(%q) = %q, %q, %v", c.in, d, l, ok)
		}
	}
}

// The distro's scripts run in the local shell, on real files.
func TestDistroFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	old := distroShell
	t.Cleanup(func() { distroShell = old })
	distroShell = func(_, script string, args ...string) *exec.Cmd {
		return exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...)
	}
	dir := t.TempDir()
	real, link := filepath.Join(dir, "dot files", "real"), filepath.Join(dir, "link")
	if err := writeFile(asUNC(real), []byte("one\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := writeChecked(asUNC(link), []byte("one\n"), []byte("two\n"), asUNC(dir), time.Now()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("link was replaced: %v %v", fi.Mode(), err)
	}
	if b, err := readFile(asUNC(link)); err != nil || string(b) != "two\n" {
		t.Errorf("read = %q, %v", b, err)
	}
	if fi, err := os.Stat(real); err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, %v; want 0640", fi.Mode().Perm(), err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "backups", "*"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v", backups)
	}
	if fi, _ := os.Stat(backups[0]); fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v", fi.Mode().Perm())
	}
	if _, err := readFile(asUNC(filepath.Join(dir, "none"))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "dot files", ".qm.*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestHookCommandWSL(t *testing.T) {
	tg := target.Target{Kind: target.WSL, Distro: "Ubuntu", Claude: `\\wsl.localhost\Ubuntu\home\alice\.claude`, State: `\\wsl.localhost\Ubuntu\home\alice\state`}
	bin, args := hookCommand("install", tg, true)
	want := append(wslQM("Ubuntu"), "install", "--settings", "/home/alice/.claude/settings.json", "--state", "/home/alice/state", "-n")
	if bin != "wsl.exe" || !reflect.DeepEqual(args, want) {
		t.Errorf("hookCommand = %s %q", bin, args)
	}
}
