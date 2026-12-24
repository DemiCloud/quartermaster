package dlog

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func boolPtr(b bool) *bool { return &b }

func TestValidClass(t *testing.T) {
	for _, tc := range []struct {
		in string
		ok bool
	}{{"", true}, {"read", true}, {"code-small_2", true}, {"Read", false}, {"a b", false}, {"fix the bug in auth.go please", false}} {
		if got := ValidClass(tc.in); got != tc.ok {
			t.Errorf("ValidClass(%q) = %v, want %v", tc.in, got, tc.ok)
		}
	}
}

func TestFailed(t *testing.T) {
	tests := []struct {
		name string
		e    Event
		want bool
	}{
		{"ok nil means success", Event{}, false},
		{"ok true", Event{OK: boolPtr(true)}, false},
		{"ok false", Event{OK: boolPtr(false)}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.e.Failed(); got != tc.want {
				t.Fatalf("Failed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAppendPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	root := t.TempDir()
	path := filepath.Join(root, "new", "log.jsonl")
	if err := Append(path, Event{Tier: "t"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		path string
		want os.FileMode
	}{
		{"dir", filepath.Dir(path), 0o700},
		{"file", path, 0o600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fi, err := os.Stat(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := fi.Mode().Perm(); got != tc.want {
				t.Fatalf("mode %o, want %o", got, tc.want)
			}
		})
	}
}

func TestDefaultPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	t.Run("QM_LOG set", func(t *testing.T) {
		t.Setenv("QM_LOG", "/tmp/qm/log.jsonl")
		if got := DefaultPath(); got != "/tmp/qm/log.jsonl" {
			t.Fatalf("DefaultPath() = %q, want %q", got, "/tmp/qm/log.jsonl")
		}
	})
	t.Run("QM_LOG unset", func(t *testing.T) {
		t.Setenv("QM_LOG", "")
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("no home dir: %v", err)
		}
		want := filepath.Join(home, ".local", "share", "delegation", "log.jsonl")
		if got := DefaultPath(); got != want {
			t.Fatalf("DefaultPath() = %q, want %q", got, want)
		}
	})
}

func TestSince(t *testing.T) {
	ev := []Event{{TS: 1}, {TS: 5}, {TS: 10}, {TS: 10}}
	tests := []struct {
		cutoff int64
		want   int
	}{
		{0, 4},
		{1, 3},
		{9, 2},
		{10, 0},
		{100, 0},
	}
	for _, tc := range tests {
		t.Run("cutoff="+strconv.FormatInt(tc.cutoff, 10), func(t *testing.T) {
			got := Since(ev, tc.cutoff)
			if len(got) != tc.want {
				t.Fatalf("len(Since) = %d, want %d (%+v)", len(got), tc.want, got)
			}
		})
	}
}

func TestAppendReadAllRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", "log.jsonl")

	e1 := Event{TS: 1, Tier: "local", CWD: "proj", Tin: 10, Tout: 5, Secs: 1.25}
	if err := Append(path, e1); err != nil {
		t.Fatalf("Append(e1): %v", err)
	}

	// A malformed line and a blank line in the middle of the file.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	if _, err := f.WriteString("{not json\n\n"); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	e2 := Event{TS: 2, Tier: "gemini", OK: boolPtr(false)}
	if err := Append(path, e2); err != nil {
		t.Fatalf("Append(e2): %v", err)
	}

	got, err := ReadAll(path)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2: %+v", len(got), got)
	}
	if !reflect.DeepEqual(got[0], e1) {
		t.Fatalf("got[0] = %+v, want %+v", got[0], e1)
	}
	if !reflect.DeepEqual(got[1], e2) {
		t.Fatalf("got[1] = %+v, want %+v", got[1], e2)
	}
}

func TestAppendSetsTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	before := time.Now().Unix()
	if err := Append(path, Event{Tier: "local"}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	after := time.Now().Unix()
	ev, err := ReadAll(path)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(ev) != 1 {
		t.Fatalf("len(ev) = %d, want 1", len(ev))
	}
	if ev[0].TS < before || ev[0].TS > after {
		t.Fatalf("TS = %d, want in [%d, %d]", ev[0].TS, before, after)
	}
}

func TestReadAllMissing(t *testing.T) {
	ev, err := ReadAll(filepath.Join(t.TempDir(), "nope.jsonl"))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if ev != nil {
		t.Fatalf("ev = %+v, want nil", ev)
	}
}
