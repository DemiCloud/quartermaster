package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readIn(cwd, path string, extra map[string]any) Input {
	ti := map[string]any{"file_path": path}
	for k, v := range extra {
		ti[k] = v
	}
	return Input{ToolName: "Read", ToolInput: ti, CWD: cwd, SessionID: "s1"}
}

func TestReadsCheckReads(t *testing.T) {
	cwd := t.TempDir()
	cfg := Reads{StateDir: t.TempDir(), Now: time.Now()}
	big := filepath.Join(cwd, "big.txt")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", 40000)), 0o644); err != nil {
		t.Fatal(err)
	}

	mid := func(name string) string {
		p := filepath.Join(cwd, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", 5000)), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, c := mid("a"), mid("b"), mid("c")
	if d := ReadsCheck(readIn(cwd, a, nil), cfg); d != nil {
		t.Fatalf("1st read denied: %s", d.Reason)
	}
	if d := ReadsCheck(readIn(cwd, a, nil), cfg); d != nil {
		t.Fatalf("repeat read of same file denied: %s", d.Reason)
	}
	if d := ReadsCheck(readIn(cwd, b, nil), cfg); d != nil {
		t.Fatalf("2nd file denied: %s", d.Reason)
	}
	if d := ReadsCheck(readIn(cwd, c, nil), cfg); d == nil || !strings.Contains(d.Reason, "3 files") {
		t.Fatalf("3rd file want deny, got %v", d)
	}

	cfg.StateDir = t.TempDir()
	for _, n := range []string{"t1", "t2", "t3", "t4"} {
		p := filepath.Join(cwd, n)
		if err := os.WriteFile(p, []byte("tiny\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if d := ReadsCheck(readIn(cwd, p, nil), cfg); d != nil {
			t.Fatalf("tiny file %s denied: %s", n, d.Reason)
		}
	}

	cfg.StateDir = t.TempDir()
	if d := ReadsCheck(readIn(cwd, "/a", map[string]any{"limit": float64(400)}), cfg); d == nil || !strings.Contains(d.Reason, "300+") {
		t.Fatalf("long read want deny, got %v", d)
	}
	cfg.StateDir = t.TempDir()
	if d := ReadsCheck(readIn(cwd, big, nil), cfg); d == nil || !strings.Contains(d.Reason, "large file") {
		t.Fatalf("large unbounded read want deny, got %v", d)
	}
	if d := ReadsCheck(readIn(cwd, big, map[string]any{"limit": float64(50)}), cfg); d != nil {
		t.Fatalf("bounded read of large file denied: %s", d.Reason)
	}
}

func TestReadsCheckWindowExpires(t *testing.T) {
	cwd := t.TempDir()
	cfg := Reads{StateDir: t.TempDir(), Now: time.Now().Add(-20 * time.Minute)}
	for _, n := range []string{"a", "b", "c"} {
		p := filepath.Join(cwd, n)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", 9000)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ReadsCheck(readIn(cwd, filepath.Join(cwd, "a"), nil), cfg)
	ReadsCheck(readIn(cwd, filepath.Join(cwd, "b"), nil), cfg)
	cfg.Now = time.Now()
	if d := ReadsCheck(readIn(cwd, filepath.Join(cwd, "c"), nil), cfg); d != nil {
		t.Fatalf("old reads should have expired: %s", d.Reason)
	}
}

func TestReadsCheckEdits(t *testing.T) {
	cwd := t.TempDir()
	cfg := Reads{StateDir: t.TempDir(), Now: time.Now()}
	long := strings.Repeat("l\n", 25)
	tests := []struct {
		name string
		in   Input
		deny bool
	}{
		{"short write", Input{ToolName: "Write", ToolInput: map[string]any{"file_path": "/x.go", "content": "a\nb"}, CWD: cwd}, false},
		{"long write", Input{ToolName: "Write", ToolInput: map[string]any{"file_path": "/x.go", "content": long}, CWD: cwd}, true},
		{"long edit", Input{ToolName: "Edit", ToolInput: map[string]any{"file_path": "/x.go", "new_string": long}, CWD: cwd}, true},
		{"scratch exempt", Input{ToolName: "Write", ToolInput: map[string]any{"file_path": "/r/.scratch/x.md", "content": long}, CWD: cwd}, false},
		{"claude exempt", Input{ToolName: "Write", ToolInput: map[string]any{"file_path": "/h/.claude/x.md", "content": long}, CWD: cwd}, false},
		{"subagent exempt", Input{ToolName: "Write", AgentID: "a1", ToolInput: map[string]any{"file_path": "/x.go", "content": long}, CWD: cwd}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReadsCheck(tt.in, cfg) != nil; got != tt.deny {
				t.Fatalf("deny = %v, want %v", got, tt.deny)
			}
		})
	}
}

func TestReadsCheckAck(t *testing.T) {
	cwd := t.TempDir()
	cfg := Reads{StateDir: t.TempDir(), Now: time.Now()}
	in := Input{ToolName: "Write", ToolInput: map[string]any{"file_path": "/x.go", "content": strings.Repeat("l\n", 25)}, CWD: cwd}
	ack := filepath.Join(cwd, ".scratch", "ladder-ack")
	if err := os.MkdirAll(filepath.Dir(ack), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ack, []byte("too short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadsCheck(in, cfg) == nil {
		t.Fatal("short ack should not unlock")
	}
	if err := os.WriteFile(ack, []byte("local: unsuitable because X; free: Y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := ReadsCheck(in, cfg); d != nil {
		t.Fatalf("fresh ack should unlock: %s", d.Reason)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(ack, old, old); err != nil {
		t.Fatal(err)
	}
	if ReadsCheck(in, cfg) == nil {
		t.Fatal("stale ack should not unlock")
	}
}

func TestReadsDecideAckBypass(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("line\n", 30)
	in := Input{ToolName: "Write", CWD: dir, ToolInput: map[string]any{"file_path": filepath.Join(dir, "a.go"), "content": long}}
	c := Reads{StateDir: filepath.Join(dir, "state")}
	if d, b := ReadsDecide(in, c); d == nil || b {
		t.Fatalf("no ack: want deny, got %v bypass=%v", d, b)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".scratch", "ladder-ack"), []byte("local: x; free: y; haiku: z"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d, b := ReadsDecide(in, c); d != nil || !b {
		t.Fatalf("ack: want bypass, got %v bypass=%v", d, b)
	}
	small := Input{ToolName: "Write", CWD: dir, ToolInput: map[string]any{"file_path": filepath.Join(dir, "b.go"), "content": "x"}}
	if d, b := ReadsDecide(small, c); d != nil || b {
		t.Fatalf("small write under ack: want plain allow, got %v bypass=%v", d, b)
	}
}
