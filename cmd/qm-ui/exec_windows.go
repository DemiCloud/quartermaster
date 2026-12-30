package main

import (
	"os/exec"
	"syscall"
)

// command is exec.Command without the console window a GUI would flash.
func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
