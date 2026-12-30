//go:build !windows

package main

import "os/exec"

// command is exec.Command; on Windows it also hides the console window.
func command(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }
