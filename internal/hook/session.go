package hook

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Session configures the session-lifecycle hooks (autonomous mode, context
// checkpoint, handoff injection). State lives under StateDir, never in the
// user's repo. Zero values fall back to the defaults noted on each field.
type Session struct {
	StateDir string        // required: autonomous/ and checkpoint/ live here
	Home     string        // user home; the workspace root is Home/Projects
	Now      time.Time     // default time.Now()
	Min      int           // context tokens that trigger a checkpoint on a question; default 60000
	Any      int           // context tokens that trigger on any stop; default 80000
	Cooldown time.Duration // minimum gap between checkpoints per session; default 15m
	ArmFor   time.Duration // autonomous mode lifetime; default 9h
}

func (s Session) now() time.Time {
	if s.Now.IsZero() {
		return time.Now()
	}
	return s.Now
}

// sessionFile is the per-session state file under dir, with the id reduced to
// a safe base name.
func (s Session) sessionFile(dir, sid string) string {
	b := filepath.Base(sid)
	if sid == "" || b == "." || b == string(filepath.Separator) {
		b = "x"
	}
	return filepath.Join(s.StateDir, dir, b)
}

// armedUntil reads the autonomous-mode deadline for a session.
func (s Session) armedUntil(sid string) (time.Time, bool) {
	b, err := os.ReadFile(s.sessionFile("autonomous", sid))
	if err != nil {
		return time.Time{}, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return time.Time{}, false
	}
	sec := math.Floor(f)
	return time.Unix(int64(sec), int64((f-sec)*1e9)), true
}

var (
	armRe    = regexp.MustCompile(`going to bed|while i sleep|while i'm asleep|going to sleep|heading to bed`)
	disarmRe = regexp.MustCompile(`\b(i'm back|im back|good morning|stop working|autonomous off)\b`)
)

// AutonomousStart is the UserPromptSubmit hook: it arms autonomous mode on
// "going to bed" style prompts and disarms it on "stop" / "I'm back". It
// returns the hook output to print, or nil.
func AutonomousStart(in Input, s Session) []byte {
	p := strings.ToLower(in.Prompt)
	f := s.sessionFile("autonomous", in.SessionID)
	switch {
	case armRe.MatchString(p):
		d := s.ArmFor
		if d <= 0 {
			d = 9 * time.Hour
		}
		if os.MkdirAll(filepath.Dir(f), 0o700) != nil {
			return nil
		}
		until := float64(s.now().Add(d).UnixNano()) / 1e9
		if os.WriteFile(f, []byte(strconv.FormatFloat(until, 'f', 3, 64)), 0o600) != nil {
			return nil
		}
		return mustJSON(map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "UserPromptSubmit",
			"additionalContext": fmt.Sprintf("AUTONOMOUS MODE armed for %dh. Do not end your turn with a summary: a Stop hook will push you "+
				"back to work. Follow the delegation ladder (local, free-ask, Haiku, Sonnet). Keep a queue in .scratch/STATUS.md. "+
				"Only if truly blocked, write the reason to .scratch/BLOCKED and stop.", int(d.Hours())),
		}})
	case disarmRe.MatchString(p):
		_ = os.Remove(f)
	}
	return nil
}

// AutonomousStop is the Stop hook: while autonomous mode is armed and
// unexpired it refuses to stop, unless .scratch/BLOCKED exists or a background
// queue runner is alive (it wakes the session when it exits).
func AutonomousStop(in Input, s Session) []byte {
	until, ok := s.armedUntil(in.SessionID)
	if !ok || s.now().After(until) {
		return nil
	}
	cwd := in.CWD
	if cwd == "" {
		cwd = "."
	}
	if _, err := os.Stat(filepath.Join(cwd, ".scratch", "BLOCKED")); err == nil {
		return nil
	}
	pids, _ := filepath.Glob(filepath.Join(cwd, ".scratch", "queue", "runner.*.pid"))
	for _, pf := range pids {
		b, err := os.ReadFile(pf)
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || pid <= 0 {
			continue
		}
		if pidAlive(pid) {
			return nil
		}
	}
	return mustJSON(map[string]any{"decision": "block", "reason": "Autonomous mode is on (user is asleep). Do not summarize or stop. " +
		"Read .scratch/STATUS.md, pick the next item, queue local-agent tasks as .scratch/queue/NNN.sh files, start `local-queue` " +
		"with run_in_background, then stop (you will be woken when it exits). Do not poll. If truly blocked on something only the " +
		"user can resolve, write why to .scratch/BLOCKED, then stop."})
}

var (
	trailRe = regexp.MustCompile("[\\s*_`\"')\\]]+$")
	askRe   = regexp.MustCompile(`(?i)\b(want me to|do you want|should i|shall i|say the word)\b`)
)

// endsInQuestion reports whether a turn's last message asks the user something.
func endsInQuestion(msg string) bool {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(msg), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return false
	}
	if strings.HasSuffix(trailRe.ReplaceAllString(lines[len(lines)-1], ""), "?") {
		return true
	}
	tail := lines
	if len(tail) > 3 {
		tail = tail[len(tail)-3:]
	}
	return askRe.MatchString(strings.Join(tail, "\n"))
}

// contextTokens returns the prompt size of the latest assistant usage record
// in the last 600 KB of a transcript, or 0.
func contextTokens(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0
	}
	start := end - 600_000
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return 0
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return 0
	}
	lines := bytes.Split(b, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var rec struct {
			Message struct {
				Usage *struct {
					In     int  `json:"input_tokens"`
					CW     int  `json:"cache_creation_input_tokens"`
					CR     int  `json:"cache_read_input_tokens"`
					Output *int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(lines[i], &rec) != nil {
			continue
		}
		if u := rec.Message.Usage; u != nil && u.Output != nil {
			return u.In + u.CW + u.CR
		}
	}
	return 0
}

// handoffPath is where a session's handoff lives: Home/Projects/.meta in the
// workspace root, else cwd/.scratch.
func (s Session) handoffPath(cwd string) string {
	if cwd == "" {
		cwd = "."
	}
	if realPath(cwd) == realPath(filepath.Join(s.Home, "Projects")) {
		return filepath.Join(s.Home, "Projects", ".meta", "HANDOFF.md")
	}
	return filepath.Join(cwd, ".scratch", "HANDOFF.md")
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// CheckpointStop is the Stop hook that makes Claude write a handoff before it
// waits on the user at a large context. It skips: stop_hook_active,
// autonomous mode, small contexts, a fresh handoff and a recent firing.
func CheckpointStop(in Input, s Session) []byte {
	if in.StopHookActive {
		return nil
	}
	now := s.now()
	if until, ok := s.armedUntil(in.SessionID); ok && now.Before(until) {
		return nil
	}
	if strings.TrimSpace(in.LastAssistantMessage) == "" {
		return nil
	}
	need := orInt(s.Any, 80000)
	if endsInQuestion(in.LastAssistantMessage) {
		need = orInt(s.Min, 60000)
	}
	ctx := contextTokens(in.TranscriptPath)
	if ctx < need {
		return nil
	}
	path := s.handoffPath(in.CWD)
	if fi, err := os.Stat(path); err == nil && now.Sub(fi.ModTime()) < 5*time.Minute {
		return nil
	}
	mark := s.sessionFile("checkpoint", in.SessionID)
	if fi, err := os.Stat(mark); err == nil && now.Sub(fi.ModTime()) < orDefault(s.Cooldown, 15*time.Minute) {
		return nil
	}
	if os.MkdirAll(filepath.Dir(mark), 0o700) != nil || os.WriteFile(mark, nil, 0o600) != nil {
		return nil
	}
	_ = os.Chtimes(mark, now, now)
	return mustJSON(map[string]any{"decision": "block", "reason": fmt.Sprintf(
		"Checkpoint: context is ~%dK tokens and you are about to wait on the user. "+
			"First write %s (create the directory; overwrite; under ~40 lines, for a fresh session with no memory of this one) "+
			"with sections Goal, Done (commit hashes), State (uncommitted, half-done), Next (ordered steps, include the pending "+
			"question and your recommended answer), Key files, Decisions and gotchas. Then repeat your question to the user "+
			"and add one line: 'Handoff saved. Type /clear to continue with a lean context; it resumes automatically.'"+
			"Do nothing else.", ctx/1000, path)})
}

// HandoffStart is the SessionStart hook for compaction: HandoffText as added
// context. It does not start a turn.
func HandoffStart(in Input, s Session) []byte {
	text := HandoffText(in, s)
	if text == "" {
		return nil
	}
	return mustJSON(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "SessionStart", "additionalContext": text,
	}})
}

// HandoffText returns the handoff prompt once, else "". A consumed marker (the
// handoff's mtime) stops a stale file from being used again. It never writes
// in the repo.
func HandoffText(in Input, s Session) string {
	path := s.handoffPath(in.CWD)
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	mtime := fi.ModTime().UnixNano()
	sum := sha1.Sum([]byte(path))
	mark := filepath.Join(s.StateDir, "checkpoint", "consumed-"+hex.EncodeToString(sum[:])[:16])
	if b, err := os.ReadFile(mark); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && n >= mtime {
			return ""
		}
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if os.MkdirAll(filepath.Dir(mark), 0o700) != nil || os.WriteFile(mark, []byte(strconv.FormatInt(mtime, 10)), 0o600) != nil {
		return ""
	}
	return "Handoff from the previous context (" + path + "), loaded automatically; /pickup is not needed. " +
		"Check that its State matches `git status` and `git log --oneline -5`, note any drift, " +
		"summarize goal/state/next in 3 lines, and continue with the Next step unless the user says otherwise.\n\n" + string(text)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
