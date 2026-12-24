//go:build windows

package hook

import "syscall"

// pidAlive reports whether a process with this id is still running. A handle
// can outlive its process, so the exit code is checked as well.
func pidAlive(pid int) bool {
	const queryLimited, stillActive = 0x1000, 259
	h, err := syscall.OpenProcess(queryLimited, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}
