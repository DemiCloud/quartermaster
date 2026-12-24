//go:build windows

package main

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs line through cmd.exe, passing it verbatim so cmd's own quoting applies.
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	c := exec.CommandContext(ctx, "cmd")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd /c " + line}
	return c
}
