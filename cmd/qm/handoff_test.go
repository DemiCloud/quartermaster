package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The wake form must exit 2 with the handoff as plain text, once; that is what
// makes an asyncRewake hook start a turn.
func TestHookSessionHandoffWake(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".scratch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".scratch", "HANDOFF.md"), []byte("Goal: ship"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{2, 0} {
		var out bytes.Buffer
		in := strings.NewReader(`{"cwd":"` + filepath.ToSlash(cwd) + `","session_id":"s1"}`)
		rc := runHook([]string{"session-handoff", "--wake"}, in, &out)
		if rc != want {
			t.Fatalf("rc %d, want %d (%s)", rc, want, out.String())
		}
		if got := strings.HasSuffix(out.String(), "Goal: ship"); got != (want == 2) {
			t.Errorf("output %q at rc %d", out.String(), rc)
		}
	}
}

func TestInstallOpsWakeOnlyOnClear(t *testing.T) {
	for _, op := range installOps("qm") {
		if want := op.Event == "SessionStart" && op.Matcher == "clear"; op.Wake != want {
			t.Errorf("%s/%q Wake = %v", op.Event, op.Matcher, op.Wake)
		}
		if op.Wake != strings.HasSuffix(op.Command, " --wake") {
			t.Errorf("%s: Wake and --wake disagree", op.Command)
		}
	}
}
