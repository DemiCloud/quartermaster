package paths

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths and file modes")
	}
	tests := []struct {
		name, qm, xdg, home, want string
	}{
		{"qm_state wins", "/a/state", "/x", "/h", "/a/state"},
		{"xdg", "", "/x", "/h", filepath.Join("/x", "quartermaster")},
		{"home default", "", "", "/h", filepath.Join("/h", ".local", "state", "quartermaster")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("QM_STATE", tc.qm)
			t.Setenv("XDG_STATE_HOME", tc.xdg)
			t.Setenv("HOME", tc.home)
			if got := State(); got != tc.want {
				t.Fatalf("State() = %q, want %q", got, tc.want)
			}
		})
	}
}
