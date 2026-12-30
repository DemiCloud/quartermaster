package main

// A WSL target's files are read and written by a shell inside the distro:
// over \\wsl.localhost, Windows cannot follow Linux symlinks (they read as
// absent) and a write loses the file's mode.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"

	demibase "github.com/DemiCloud/DemiBase"
)

const uncPrefix = `\\wsl.localhost\`

// splitUNC splits a path made by wsl.UNC into the distro and the Linux path.
func splitUNC(p string) (distro, linux string, ok bool) {
	rest, ok := strings.CutPrefix(p, uncPrefix)
	if !ok {
		return "", "", false
	}
	// filepath.Join gives \ on Windows and / elsewhere.
	distro, linux, ok = strings.Cut(strings.ReplaceAll(rest, `\`, "/"), "/")
	return distro, "/" + linux, ok && distro != ""
}

const (
	absent     = 44 // readScript's exit status for no file
	readScript = `[ -e "$1" ] || exit 44; exec cat -- "$1"`
	// writeScript follows symlinks, keeps the mode of an existing file and
	// replaces it only once all of stdin ($3 bytes) has arrived.
	writeScript = `set -e
umask 077
t=$(readlink -f -- "$1") || t=$1
mkdir -p -- "$(dirname -- "$t")"
m=$(stat -c %a -- "$t" 2>/dev/null) || m=$2
tmp=$(mktemp "$(dirname -- "$t")/.qm.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
cat >"$tmp"
[ "$(wc -c <"$tmp")" -eq "$3" ]
chmod "$m" "$tmp"
mv -f -- "$tmp" "$t"`
)

// distroShell is the command that runs a script in distro; tests replace it.
var distroShell = func(distro, script string, args ...string) *exec.Cmd {
	return command("wsl.exe", append([]string{"-d", distro, "--exec", "sh", "-c", script, "sh"}, args...)...)
}

func runShell(cmd *exec.Cmd, path string) ([]byte, error) {
	var out, msg bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &msg
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out.Bytes(), nil
	case errors.As(err, &exit) && exit.ExitCode() == absent:
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	return nil, fmt.Errorf("%s: %w: %s", path, err, strings.TrimSpace(msg.String()))
}

// readFile is os.ReadFile for any target's files.
func readFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	distro, linux, ok := splitUNC(path)
	if err == nil || !ok {
		return b, err
	}
	// A symlink reads as absent from Windows, so ask the distro.
	return runShell(distroShell(distro, readScript, linux), path)
}

// writeFile is demibase.WriteFile for any target's files. On a WSL target
// perm applies to a new file only.
func writeFile(path string, data []byte, perm fs.FileMode) error {
	distro, linux, ok := splitUNC(path)
	if !ok {
		return demibase.WriteFile(path, data, perm)
	}
	cmd := distroShell(distro, writeScript, linux, strconv.FormatUint(uint64(perm.Perm()), 8), strconv.Itoa(len(data)))
	cmd.Stdin = bytes.NewReader(data)
	_, err := runShell(cmd, path)
	return err
}
