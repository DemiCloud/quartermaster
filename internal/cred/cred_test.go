package cred

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newStore(t *testing.T) Store {
	t.Helper()
	return Store{Path: filepath.Join(t.TempDir(), "sub", "credentials.json")}
}

func TestSetGetDeleteNames(t *testing.T) {
	s := newStore(t)
	if err := s.Set("b", "two"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("a", "one"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("a")
	if err != nil || got != "one" {
		t.Fatalf("Get(a) = %q, %v", got, err)
	}
	names, _ := s.Names()
	if !reflect.DeepEqual(names, []string{"a", "b"}) {
		t.Errorf("Names = %v", names)
	}
	ok, err := s.Delete("a")
	if err != nil || !ok {
		t.Fatalf("Delete(a) = %v, %v", ok, err)
	}
	if ok, _ := s.Delete("a"); ok {
		t.Error("second Delete(a) reported true")
	}
	if _, err := s.Get("a"); err == nil {
		t.Error("Get after delete succeeded")
	}
}

func TestFileModes(t *testing.T) {
	s := newStore(t)
	if err := s.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(s.Path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %04o, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(s.Path))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %04o, want 0700", di.Mode().Perm())
	}
}

func TestLooseModeRefused(t *testing.T) {
	s := newStore(t)
	if err := s.Set("k", "supersecret"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.Path, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Get("k")
	if err == nil {
		t.Fatal("Get on 0644 file succeeded")
	}
	if strings.Contains(err.Error(), "supersecret") {
		t.Error("error leaks secret")
	}
}

func TestSetRejects(t *testing.T) {
	s := newStore(t)
	for _, name := range []string{"", "has space", "a:b"} {
		if err := s.Set(name, "v"); err == nil {
			t.Errorf("Set(%q) succeeded", name)
		}
	}
	if err := s.Set("ok", ""); err == nil {
		t.Error("Set with empty value succeeded")
	}
}

func TestCorruptFileDoesNotLeak(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path, []byte(`{"secrets": {"k": "topsecret"`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Get("k")
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("err = %v", err)
	}
}

func TestResolve(t *testing.T) {
	s := newStore(t)
	if err := s.Set("gem", "from-store"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QM_TEST_KEY", "from-env")
	t.Setenv("QM_TEST_EMPTY", "")
	cases := []struct {
		ref, want string
		wantErr   bool
	}{
		{"store:gem", "from-store", false},
		{"store:missing", "", true},
		{"env:QM_TEST_KEY", "from-env", false},
		{"env:QM_TEST_EMPTY", "", true},
		{"cmd:echo from-cmd", "from-cmd", false},
		{"cmd:false", "", true},
		{"cmd:true", "", true},
		{"cmd:qm-no-such-binary", "", true},
		{"vault:x", "", true},
		{"store:", "", true},
		{"plain", "", true},
	}
	for _, tc := range cases {
		got, err := s.Resolve(tc.ref)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("Resolve(%q) = %q, %v", tc.ref, got, err)
		}
	}
}

func TestCmdErrorDoesNotEchoOutput(t *testing.T) {
	s := newStore(t)
	_, err := s.Resolve("cmd:sh -c echo-leaked-token;exit-1")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "leaked") {
		t.Errorf("error leaks command output: %v", err)
	}
}

func TestRedact(t *testing.T) {
	got := Redact("key=abc123 and abc123", "abc123", "")
	if got != "key=*** and ***" {
		t.Errorf("Redact = %q", got)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("QM_CREDENTIALS", "/x/c.json")
	if DefaultPath() != "/x/c.json" {
		t.Error("QM_CREDENTIALS ignored")
	}
	t.Setenv("QM_CREDENTIALS", "")
	t.Setenv("XDG_STATE_HOME", "/xdg")
	if DefaultPath() != filepath.Join("/xdg", "quartermaster", "credentials.json") {
		t.Errorf("DefaultPath = %q", DefaultPath())
	}
}
