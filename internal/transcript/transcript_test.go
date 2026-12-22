package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func msg(ts, id, model string, in, cw, cr, out int, side bool) string {
	s := "false"
	if side {
		s = "true"
	}
	return `{"timestamp":"` + ts + `","isSidechain":` + s + `,"message":{"id":"` + id + `","model":"` + model +
		`","content":"secret text","usage":{"input_tokens":` + itoa(in) + `,"cache_creation_input_tokens":` + itoa(cw) +
		`,"cache_read_input_tokens":` + itoa(cr) + `,"output_tokens":` + itoa(out) + `}}}`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestScan(t *testing.T) {
	root := t.TempDir()
	since := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	const new, old = "2026-12-21T10:00:00.000Z", "2026-12-01T10:00:00.000Z"
	write(t, filepath.Join(root, "proj-a", "s1.jsonl"),
		msg(new, "m1", "claude-sonnet-5-5", 2, 100, 1000, 10, false), // streamed: logged twice
		msg(new, "m1", "claude-sonnet-5-5", 2, 100, 1000, 50, false), // final record wins
		msg(new, "m2", "claude-sonnet-5-5", 1, 0, 500, 5, false),
		msg(old, "m3", "claude-sonnet-5-5", 9, 9, 9, 9, false), // before the window
		`{"timestamp":"`+new+`","message":{"content":"no usage here"}}`,
		"not json but mentions usage",
	)
	write(t, filepath.Join(root, "proj-a", "s1", "subagents", "agent-x.jsonl"),
		msg(new, "m4", "claude-haiku-5-5", 7, 0, 0, 3, true),
	)

	rows, err := Scan(root, since)
	if err != nil {
		t.Fatal(err)
	}
	want := []Row{
		{Model: "claude-sonnet-5-5", Msgs: 2, In: 3, CacheWrite: 100, CacheRead: 1500, Out: 55},
		{Model: "claude-haiku-5-5", Sub: true, Msgs: 1, In: 7, Out: 3},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestScanMissingRootAndStaleFile(t *testing.T) {
	rows, err := Scan(filepath.Join(t.TempDir(), "nope"), time.Now())
	if err != nil || rows != nil {
		t.Fatalf("missing root: rows=%v err=%v", rows, err)
	}
	root := t.TempDir()
	p := filepath.Join(root, "p", "s.jsonl")
	write(t, p, msg("2026-12-21T10:00:00Z", "m1", "claude-sonnet-5-5", 1, 1, 1, 1, false))
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(p, stale, stale); err != nil {
		t.Fatal(err)
	}
	rows, err = Scan(root, time.Now().Add(-24*time.Hour))
	if err != nil || len(rows) != 0 {
		t.Fatalf("stale file should be skipped: rows=%v err=%v", rows, err)
	}
}
