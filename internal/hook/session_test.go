package hook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func newSession(t *testing.T) Session {
	t.Helper()
	return Session{StateDir: t.TempDir(), Home: t.TempDir(), Now: t0}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAutonomousStart(t *testing.T) {
	tests := []struct {
		name, prompt string
		arm, disarm  bool
	}{
		{"arm bed", "I'm Going to bed now", true, false},
		{"arm asleep", "work while I sleep", true, false},
		{"disarm back", "I'm back", false, true},
		{"disarm word", "stop working", false, true},
		{"neutral", "fix the bug", false, false},
		{"no substring disarm", "the goodmorning table", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(t)
			f := s.sessionFile("autonomous", "s1")
			write(t, f, "1")
			out := AutonomousStart(Input{Prompt: tt.prompt, SessionID: "s1"}, s)
			if (out != nil) != tt.arm {
				t.Fatalf("output %q, arm=%v", out, tt.arm)
			}
			_, err := os.Stat(f)
			if tt.disarm && err == nil {
				t.Error("state file not removed")
			}
			if !tt.disarm && err != nil {
				t.Error("state file removed")
			}
			if tt.arm {
				until, ok := s.armedUntil("s1")
				if !ok || until.Sub(t0) != 9*time.Hour {
					t.Errorf("until %v ok=%v", until, ok)
				}
				if !strings.Contains(string(out), "armed for 9h") {
					t.Errorf("output %s", out)
				}
			}
		})
	}
}

func TestAutonomousStop(t *testing.T) {
	live := exec.Command("sleep", "30")
	if err := live.Start(); err != nil {
		t.Skip("no sleep binary")
	}
	t.Cleanup(func() { _ = live.Process.Kill(); _ = live.Wait() })

	tests := []struct {
		name  string
		setup func(t *testing.T, s Session, cwd string)
		block bool
	}{
		{"not armed", func(t *testing.T, s Session, cwd string) {}, false},
		{"armed", func(t *testing.T, s Session, cwd string) { arm(t, s, 1) }, true},
		{"expired", func(t *testing.T, s Session, cwd string) { arm(t, s, -1) }, false},
		{"blocked file", func(t *testing.T, s Session, cwd string) {
			arm(t, s, 1)
			write(t, filepath.Join(cwd, ".scratch", "BLOCKED"), "why")
		}, false},
		{"live runner", func(t *testing.T, s Session, cwd string) {
			arm(t, s, 1)
			write(t, filepath.Join(cwd, ".scratch", "queue", "runner.1.pid"), strconv.Itoa(live.Process.Pid))
		}, false},
		{"dead runner", func(t *testing.T, s Session, cwd string) {
			arm(t, s, 1)
			write(t, filepath.Join(cwd, ".scratch", "queue", "runner.1.pid"), "not-a-pid")
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, cwd := newSession(t), t.TempDir()
			tt.setup(t, s, cwd)
			out := AutonomousStop(Input{SessionID: "s1", CWD: cwd}, s)
			if (out != nil) != tt.block {
				t.Fatalf("output %q, block=%v", out, tt.block)
			}
			if tt.block && !strings.Contains(string(out), `"decision":"block"`) {
				t.Errorf("output %s", out)
			}
		})
	}
}

func arm(t *testing.T, s Session, hours int) {
	t.Helper()
	until := t0.Add(time.Duration(hours) * time.Hour)
	write(t, s.sessionFile("autonomous", "s1"), strconv.FormatInt(until.Unix(), 10))
}

func TestEndsInQuestion(t *testing.T) {
	tests := []struct {
		msg  string
		want bool
	}{
		{"Done.", false},
		{"", false},
		{"Which one?", true},
		{"Which one? **", true},
		{"Which one?)\n\n", true},
		{"All set.\nWant me to push?\nOr not", true},
		{"Say the word and I will.\nDone.", true},
		{"Pushed.\nNothing else.\nok\nok\nok", false},
	}
	for _, tt := range tests {
		if got := endsInQuestion(tt.msg); got != tt.want {
			t.Errorf("endsInQuestion(%q) = %v", tt.msg, got)
		}
	}
}

func transcript(t *testing.T, tokens int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.jsonl")
	body := `{"partial` + "\n" +
		`{"message":{"usage":{"input_tokens":` + strconv.Itoa(tokens-300) + `,"cache_creation_input_tokens":100,"cache_read_input_tokens":200,"output_tokens":5}}}` + "\n" +
		`{"message":{"usage":{"input_tokens":1}}}` + "\n"
	write(t, p, body)
	return p
}

func TestContextTokens(t *testing.T) {
	if got := contextTokens(transcript(t, 70000)); got != 70000 {
		t.Errorf("got %d", got)
	}
	if got := contextTokens(filepath.Join(t.TempDir(), "missing")); got != 0 {
		t.Errorf("missing file: %d", got)
	}
}

func TestCheckpointStop(t *testing.T) {
	const question = "Want me to continue?"
	tests := []struct {
		name   string
		in     func(t *testing.T, s Session) Input
		setup  func(t *testing.T, s Session, cwd string)
		fires  bool
		reason string
	}{
		{"question at 70K", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 70000)}
		}, nil, true, "~70K"},
		{"statement at 70K", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: "Done.", TranscriptPath: transcript(t, 70000)}
		}, nil, false, ""},
		{"statement at 90K", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: "Done.", TranscriptPath: transcript(t, 90000)}
		}, nil, true, ""},
		{"small context", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 10000)}
		}, nil, false, ""},
		{"stop hook active", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 90000), StopHookActive: true}
		}, nil, false, ""},
		{"autonomous armed", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 90000)}
		}, func(t *testing.T, s Session, cwd string) { arm(t, s, 1) }, false, ""},
		{"fresh handoff", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 90000)}
		}, func(t *testing.T, s Session, cwd string) {
			write(t, filepath.Join(cwd, ".scratch", "HANDOFF.md"), "x")
			_ = os.Chtimes(filepath.Join(cwd, ".scratch", "HANDOFF.md"), t0, t0)
		}, false, ""},
		{"recent firing", func(t *testing.T, s Session) Input {
			return Input{LastAssistantMessage: question, TranscriptPath: transcript(t, 90000)}
		}, func(t *testing.T, s Session, cwd string) {
			m := s.sessionFile("checkpoint", "s1")
			write(t, m, "")
			_ = os.Chtimes(m, t0.Add(-time.Minute), t0.Add(-time.Minute))
		}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, cwd := newSession(t), t.TempDir()
			if tt.setup != nil {
				tt.setup(t, s, cwd)
			}
			in := tt.in(t, s)
			in.SessionID, in.CWD = "s1", cwd
			out := CheckpointStop(in, s)
			if (out != nil) != tt.fires {
				t.Fatalf("output %q, fires=%v", out, tt.fires)
			}
			if tt.fires {
				if !strings.Contains(string(out), jsonEsc(filepath.Join(cwd, ".scratch", "HANDOFF.md"))) || !strings.Contains(string(out), tt.reason) {
					t.Errorf("output %s", out)
				}
				if CheckpointStop(in, s) != nil {
					t.Error("second call inside cooldown fired")
				}
			}
		})
	}
}

func TestCheckpointWorkspacePath(t *testing.T) {
	s := newSession(t)
	ws := filepath.Join(s.Home, "Projects")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	in := Input{SessionID: "s1", CWD: ws, LastAssistantMessage: "Want me to?", TranscriptPath: transcript(t, 90000)}
	out := CheckpointStop(in, s)
	if !strings.Contains(string(out), jsonEsc(filepath.Join(ws, ".meta", "HANDOFF.md"))) {
		t.Errorf("output %s", out)
	}
}

func TestHandoffStart(t *testing.T) {
	s, cwd := newSession(t), t.TempDir()
	in := Input{CWD: cwd, SessionID: "s1"}
	if HandoffStart(in, s) != nil {
		t.Fatal("injected with no handoff")
	}
	h := filepath.Join(cwd, ".scratch", "HANDOFF.md")
	write(t, h, "# Handoff\nGoal: ship")
	out := HandoffStart(in, s)
	if !strings.Contains(string(out), "Goal: ship") || !strings.Contains(string(out), jsonEsc(h)) {
		t.Fatalf("output %s", out)
	}
	if HandoffStart(in, s) != nil {
		t.Error("consumed handoff injected twice")
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(h, later, later); err != nil {
		t.Fatal(err)
	}
	if HandoffStart(in, s) == nil {
		t.Error("updated handoff not injected")
	}
	latest := later.Add(time.Hour)
	if err := os.Chtimes(h, latest, latest); err != nil {
		t.Fatal(err)
	}
	if got := HandoffText(in, s); !strings.HasPrefix(got, "Handoff from") || !strings.HasSuffix(got, "Goal: ship") {
		t.Errorf("text %q", got)
	}
	if HandoffText(in, s) != "" {
		t.Error("consumed handoff returned twice")
	}
	if _, err := os.Stat(filepath.Join(cwd, ".scratch", "consumed")); err == nil {
		t.Error("wrote into repo")
	}
}

// jsonEsc returns p as it appears inside a JSON string (backslashes doubled).
func jsonEsc(p string) string {
	b, _ := json.Marshal(p)
	return string(b[1 : len(b)-1])
}
