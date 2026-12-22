package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Reads configures the Read/Edit/Write checkpoint. Zero values fall back to
// the defaults noted on each field.
type Reads struct {
	StateDir    string        // per-session read history; required for Read tracking
	Now         time.Time     // default time.Now()
	AckWindow   time.Duration // default 30m
	ReadWindow  time.Duration // default 10m
	MaxFiles    int           // distinct files per ReadWindow before denial; default 3
	MaxLines    int           // Read limit that triggers denial; default 300
	MaxBytes    int64         // size of an unbounded Read that triggers denial; default 30000
	MaxEditLine int           // Edit/Write lines that trigger denial; default 20
	FilesBytes  int64         // bytes across MaxFiles distinct reads before denial; default 12000 (~300 lines)
}

type readEntry struct {
	T    float64
	Path string
	Size int64 // bytes the Read could return; 0 if unknown
}

func (e readEntry) MarshalJSON() ([]byte, error) { return json.Marshal([]any{e.T, e.Path, e.Size}) }

func (e *readEntry) UnmarshalJSON(b []byte) error {
	var v []json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil || len(v) < 2 {
		return fmt.Errorf("bad entry")
	}
	if err := json.Unmarshal(v[0], &e.T); err != nil {
		return err
	}
	if len(v) > 2 {
		_ = json.Unmarshal(v[2], &e.Size)
	}
	return json.Unmarshal(v[1], &e.Path)
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func strField(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// ReadsCheck enforces the delegation checkpoint on Read, Edit and Write: it
// denies the third distinct file read in the window, a Read of 300+ lines, a
// large unbounded Read, or an Edit/Write over 20 lines, unless
// cwd/.scratch/ladder-ack is fresh and holds a real reason. Subagents and
// paths under /.scratch/ or /.claude/ are never gated. nil means allow.
func ReadsCheck(in Input, c Reads) *Decision {
	d, _ := ReadsDecide(in, c)
	return d
}

// ReadsDecide is ReadsCheck that also reports a bypass: a fresh ladder-ack
// let through a call that would otherwise have been denied. The read history
// is recorded even while an ack is fresh.
func ReadsDecide(in Input, c Reads) (d *Decision, bypassed bool) {
	path := in.FilePath()
	if in.AgentID != "" || strings.Contains(path, "/.scratch/") || strings.Contains(path, "/.claude/") {
		return nil, false
	}
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	cwd := in.CWD
	if cwd == "" {
		cwd = "."
	}
	ack := filepath.Join(cwd, ".scratch", "ladder-ack")
	acked := false
	if fi, err := os.Stat(ack); err == nil && now.Sub(fi.ModTime()) < orDefault(c.AckWindow, 30*time.Minute) {
		if b, err := os.ReadFile(ack); err == nil && len(strings.TrimSpace(string(b))) >= 15 {
			acked = true
		}
	}

	var why string
	switch in.ToolName {
	case "Read":
		why = readWhy(in, c, path, now)
	case "Edit", "Write":
		text := strField(in.ToolInput, "content")
		if text == "" {
			text = strField(in.ToolInput, "new_string")
		}
		n := strings.Count(text, "\n") + 1
		if n > orInt(c.MaxEditLine, 20) {
			why = fmt.Sprintf("%d-line %s", n, in.ToolName)
		}
	}
	if why == "" {
		return nil, false
	}
	if acked {
		return nil, true
	}
	rule := "checkpoint-read"
	if in.ToolName != "Read" {
		rule = "checkpoint-edit"
	}
	return &Decision{Rule: rule, Reason: "Ladder checkpoint [" + rule + "] (" + why + "). " +
		"Write one line per rung (local, free-ask, scout/Haiku, worker/Sonnet) and delegate at the first suitable one; " +
		"screenshots and code are not exceptions (scout can Read images). " +
		"If every cheaper rung is truly unsuitable, write real reasons to .scratch/ladder-ack " +
		"(e.g. echo 'local: X; free: Y; haiku: Z' > .scratch/ladder-ack) and retry."}, false
}

func orInt(n, def int) int {
	if n <= 0 {
		return def
	}
	return n
}

// readWhy records the Read in the session history and returns why it should
// be denied, or "".
func readWhy(in Input, c Reads, path string, now time.Time) string {
	window := orDefault(c.ReadWindow, 10*time.Minute)
	var seen []readEntry
	var st string
	if c.StateDir != "" {
		sid := filepath.Base(in.SessionID)
		if in.SessionID == "" || sid == "." || sid == string(filepath.Separator) {
			sid = "x"
		}
		st = filepath.Join(c.StateDir, sid+".json")
		var old []readEntry
		if b, err := os.ReadFile(st); err == nil {
			_ = json.Unmarshal(b, &old)
		}
		for _, e := range old {
			if float64(now.Unix())-e.T < window.Seconds() {
				seen = append(seen, e)
			}
		}
		found := false
		for _, e := range seen {
			if e.Path == path {
				found = true
			}
		}
		if !found {
			seen = append(seen, readEntry{T: float64(now.Unix()), Path: path, Size: readSize(path, num(in.ToolInput["limit"]))})
		}
		if b, err := json.Marshal(seen); err == nil && os.MkdirAll(c.StateDir, 0o755) == nil {
			_ = os.WriteFile(st, b, 0o644)
		}
	}
	limit := num(in.ToolInput["limit"])
	switch {
	case len(seen) >= orInt(c.MaxFiles, 3) && totalSize(seen) >= int64(orInt(int(c.FilesBytes), 12000)):
		return fmt.Sprintf("%d files read in %d min", len(seen), int(window.Minutes()))
	case limit >= orInt(c.MaxLines, 300):
		return "300+ line read"
	case limit == 0:
		if fi, err := os.Stat(path); err == nil && fi.Size() > int64(orInt(int(c.MaxBytes), 30000)) {
			return "large file read"
		}
	}
	return ""
}

// readSize estimates the bytes a Read returns: the file size, capped at
// about 40 bytes a line when a limit is given.
func readSize(path string, limit int) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if n := int64(limit) * 40; limit > 0 && n < fi.Size() {
		return n
	}
	return fi.Size()
}

func totalSize(es []readEntry) int64 {
	var n int64
	for _, e := range es {
		n += e.Size
	}
	return n
}
