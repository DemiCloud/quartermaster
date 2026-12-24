package hook

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestPidAlive(t *testing.T) {
	if !pidAlive(os.Getpid()) {
		t.Fatal("own pid reported dead")
	}
	name := "true"
	if runtime.GOOS == "windows" {
		name = "cmd"
	}
	c := exec.Command(name)
	if runtime.GOOS == "windows" {
		c.Args = []string{"cmd", "/c", "exit"}
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if pidAlive(c.Process.Pid) {
		t.Fatal("exited pid reported alive")
	}
}
