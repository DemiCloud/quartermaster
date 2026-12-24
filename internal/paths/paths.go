// Package paths resolves qm's per-user directories.
package paths

import (
	demibase "github.com/DemiCloud/DemiBase"
	"os"
	"path/filepath"
	"runtime"
)

// State returns $QM_STATE, else $XDG_STATE_HOME/quartermaster, else
// ~/.local/state/quartermaster.
func State() string {
	if p := os.Getenv("QM_STATE"); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		if d, err := demibase.Find("quartermaster"); err == nil && d.State != "" {
			return d.State
		}
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "quartermaster")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "quartermaster")
}
