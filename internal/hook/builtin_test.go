package hook

import (
	"strings"
	"testing"
)

func TestBuiltinCheck(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		deny string // substring of the reason; "" means allow
	}{
		{"plain ls", "ls -la", ""},
		{"git heredoc", "git commit -m \"$(cat <<'EOF'\nmsg\nEOF\n)\"", ""},
		{"heredoc", "cat <<EOF\nhi\nEOF", "heredoc"},
		{"redirect", "echo hi > out.txt", "redirect"},
		{"append", "echo hi >> out.txt", "redirect"},
		{"dev null", "make 2>/dev/null", ""},
		{"stderr merge", "make 2>&1", ""},
		{"to dev null", "make > /dev/null", ""},
		{"pipe to tee", "make | tee log", "tee"},
		{"sed in place", "sed -i 's/a/b/' f", "sed -i"},
		{"sed stream", "sed 's/a/b/' f", ""},
		{"cat", "cat file", "Read tool"},
		{"head", "head -5 file", "Read tool"},
		{"grep", "grep -rn foo .", "Grep tool"},
		{"find", "find . -name x", "Glob tool"},
		{"quoted gt", "echo 'a > b'", ""},
		{"quoted cat word", "echo \"cat file\"", ""},
		{"override", "cat file # builtin-insufficient: need raw bytes of binary", ""},
		{"override too short", "cat file # builtin-insufficient: no", "Read tool"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := BuiltinCheck(tt.cmd)
			if tt.deny == "" {
				if d != nil {
					t.Fatalf("want allow, got %q", d.Reason)
				}
				return
			}
			if d == nil || !strings.Contains(d.Reason, tt.deny) {
				t.Fatalf("want deny containing %q, got %v", tt.deny, d)
			}
		})
	}
}
