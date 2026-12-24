//go:build windows

package hook

import "os"

// pidAlive reports whether a process with this id exists; FindProcess opens a
// handle on Windows and fails for a process that has exited.
func pidAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
