// Package paths resolves qm's per-user directories.
package paths

import (
	"os"
	"path/filepath"
)

// State returns $QM_STATE, else $XDG_STATE_HOME/quartermaster, else
// ~/.local/state/quartermaster.
func State() string {
	if p := os.Getenv("QM_STATE"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "quartermaster")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "quartermaster")
}
