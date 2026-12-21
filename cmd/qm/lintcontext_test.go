package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintContext(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.md")
	big := filepath.Join(dir, "big.md")
	line := "- a shared rule that is long enough\n"
	os.WriteFile(small, []byte(line), 0o644)
	os.WriteFile(big, []byte(strings.Repeat(line, 5)), 0o644)

	tests := []struct {
		name     string
		args     []string
		wantRC   int
		wantOut  string
		wantNone string
	}{
		{"within budget", []string{"lint", "context", small}, 0, "ok", "OVER"},
		{"over lines", []string{"lint", "context", "--max-lines", "3", big}, 1, "OVER lines 5 > 3", ""},
		{"dups", []string{"lint", "context", "--dups", "2", small, big}, 0, "dup x2:", ""},
		{"missing file", []string{"lint", "context", filepath.Join(dir, "nope.md")}, 1, "", "ok"},
		{"unknown lint target", []string{"lint", "bogus"}, 2, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errw bytes.Buffer
			rc := run(tc.args, strings.NewReader(""), &out, &errw)
			if rc != tc.wantRC {
				t.Errorf("rc = %d, want %d (out %q err %q)", rc, tc.wantRC, out.String(), errw.String())
			}
			if tc.wantOut != "" && !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("out %q lacks %q", out.String(), tc.wantOut)
			}
			if tc.wantNone != "" && strings.Contains(out.String(), tc.wantNone) {
				t.Errorf("out %q contains %q", out.String(), tc.wantNone)
			}
		})
	}
}
