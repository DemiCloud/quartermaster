package cred

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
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
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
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
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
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

// fakeRing is an in-memory keyring.
type fakeRing map[string][]byte

func (f fakeRing) Get(k string) ([]byte, bool, error) { v, ok := f[k]; return v, ok, nil }
func (f fakeRing) Set(k string, v []byte) error       { f[k] = v; return nil }
func (f fakeRing) Delete(k string) error              { delete(f, k); return nil }

func ringStore(t *testing.T, r ring) Store {
	t.Helper()
	return Store{
		Path:    filepath.Join(t.TempDir(), "c.json"),
		Keyring: true,
		open: func(context.Context) (ring, error) {
			if r == nil {
				return nil, errors.New("no keyring")
			}
			return r, nil
		},
	}
}

func TestKeyringStore(t *testing.T) {
	r := fakeRing{}
	s := ringStore(t, r)
	where, err := s.SetWhere("alice", "s3cret")
	if err != nil || where != "keyring" {
		t.Fatalf("SetWhere = %q, %v", where, err)
	}
	if _, err := os.Stat(s.Path); !os.IsNotExist(err) {
		t.Fatal("keyring set must not write the plaintext file")
	}
	if v, err := s.Get("alice"); err != nil || v != "s3cret" {
		t.Fatalf("Get = %q, %v", v, err)
	}
	// An older plaintext secret is still readable, listed once, and replaced on Set.
	plain := Store{Path: s.Path}
	if err := plain.Set("bob", "old"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("bob"); v != "old" {
		t.Fatalf("legacy Get = %q", v)
	}
	if _, err := s.SetWhere("bob", "new"); err != nil {
		t.Fatal(err)
	}
	if names, _ := plain.Names(); len(names) != 0 {
		t.Fatalf("plaintext copy not dropped: %v", names)
	}
	names, err := s.Names()
	if err != nil || len(names) != 2 || names[0] != "alice" || names[1] != "bob" {
		t.Fatalf("Names = %v, %v", names, err)
	}
	if ok, err := s.Delete("alice"); err != nil || !ok {
		t.Fatalf("Delete = %v, %v", ok, err)
	}
	if ok, _ := s.Delete("alice"); ok {
		t.Fatal("second delete should report absent")
	}
	if names, _ := s.Names(); len(names) != 1 || names[0] != "bob" {
		t.Fatalf("Names after delete = %v", names)
	}
}

func TestKeyringUnavailableFallsBackToFile(t *testing.T) {
	s := ringStore(t, nil)
	where, err := s.SetWhere("alice", "s3cret")
	if err != nil || where != "file" {
		t.Fatalf("SetWhere = %q, %v", where, err)
	}
	if v, err := s.Get("alice"); err != nil || v != "s3cret" {
		t.Fatalf("Get = %q, %v", v, err)
	}
}

func TestLoadRefusesSharedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are Unix only; Windows checks the DACL")
	}
	for _, tc := range []struct {
		perm os.FileMode
		want bool
	}{{0o600, false}, {0o640, true}, {0o604, true}} {
		p := filepath.Join(t.TempDir(), "credentials.json")
		if err := os.WriteFile(p, []byte(`{"version":1,"secrets":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, tc.perm); err != nil {
			t.Fatal(err)
		}
		_, err := Store{Path: p}.load()
		if (err != nil) != tc.want {
			t.Errorf("mode %04o: load error = %v, want error %v", tc.perm, err, tc.want)
		}
	}
}
