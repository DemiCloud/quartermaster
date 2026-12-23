package hook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// GoFmt is the PostToolUse hook for Edit|Write: it runs gofmt -w on the one
// .go file just edited. It stays silent; a missing gofmt or a file that does
// not parse leaves the file as it is.
func GoFmt(in Input) {
	p := in.FilePath()
	if !strings.HasSuffix(p, ".go") {
		return
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(in.CWD, p)
	}
	bin, err := exec.LookPath("gofmt")
	if err != nil {
		return
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, bin, "-w", p).Run()
}

// GoCheck configures the turn-end Go check.
type GoCheck struct {
	StateDir string
	Timeout  time.Duration // for all tools together; 0 means 2 minutes
}

const goCheckMaxOut = 4000

// GoCheckStop is the Stop hook that vets, lints and tests the Go packages
// with uncommitted changes and blocks the stop with the output on failure.
// It skips: stop_hook_active, a non-git cwd, no changed Go files, an
// unchanged set already passed this session. A timeout or a missing tool
// never blocks.
func GoCheckStop(in Input, c GoCheck) []byte {
	if in.StopHookActive || in.CWD == "" {
		return nil
	}
	files := changedGoFiles(in.CWD)
	if len(files) == 0 {
		return nil
	}
	sig := goSignature(files)
	mark := ""
	if c.StateDir != "" && in.SessionID != "" {
		mark = filepath.Join(c.StateDir, "gocheck", filepath.Base(in.SessionID))
		if b, err := os.ReadFile(mark); err == nil && string(b) == sig {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), orDefault(c.Timeout, 2*time.Minute))
	defer cancel()
	var failed bytes.Buffer
	for root, pkgs := range goPackages(files) {
		for _, step := range goSteps() {
			out, err := step.run(ctx, root, pkgs)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				fmt.Fprintf(&failed, "$ %s (in %s)\n%s\n", step.name, root, out)
				break
			}
		}
	}
	if failed.Len() == 0 {
		if mark != "" && os.MkdirAll(filepath.Dir(mark), 0o700) == nil {
			_ = os.WriteFile(mark, []byte(sig), 0o600)
		}
		return nil
	}
	out := failed.String()
	if len(out) > goCheckMaxOut {
		out = out[:goCheckMaxOut] + "\n[truncated]"
	}
	return mustJSON(map[string]any{"decision": "block", "reason": "Go check failed on the packages you changed; fix before finishing:\n" + out})
}

type goStep struct {
	name string
	run  func(ctx context.Context, dir string, pkgs []string) (string, error)
}

func goSteps() []goStep {
	tool := func(name string, args ...string) goStep {
		return goStep{name: name + " " + args[0], run: func(ctx context.Context, dir string, pkgs []string) (string, error) {
			bin, err := exec.LookPath(name)
			if err != nil {
				return "", nil // tool not installed: skip
			}
			cmd := exec.CommandContext(ctx, bin, append(append([]string{}, args...), pkgs...)...)
			cmd.Dir = dir
			var buf bytes.Buffer
			cmd.Stdout, cmd.Stderr = &buf, &buf
			err = cmd.Run()
			return strings.TrimSpace(buf.String()), err
		}}
	}
	return []goStep{tool("go", "vet"), tool("golangci-lint", "run"), tool("go", "test")}
}

// changedGoFiles lists existing .go files with uncommitted changes under cwd.
func changedGoFiles(cwd string) []string {
	cmd := exec.Command("git", "-C", cwd, "status", "--porcelain", "-z", "-uall", "--", "*.go")
	b, err := cmd.Output()
	if err != nil {
		return nil
	}
	top, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil
	}
	root := strings.TrimSpace(string(top))
	var out []string
	recs := strings.Split(string(b), "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		if len(r) < 4 {
			continue
		}
		if r[0] == 'R' || r[0] == 'C' {
			i++ // the next record is the rename source
		}
		p := filepath.Join(root, r[3:])
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && strings.HasSuffix(p, ".go") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func goSignature(files []string) string {
	h := sha256.New()
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			fmt.Fprintf(h, "%s %d %d\n", f, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// goPackages maps each module root to the ./dir package paths of the files.
// Files with no go.mod above them are skipped.
func goPackages(files []string) map[string][]string {
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, f := range files {
		dir := filepath.Dir(f)
		root := moduleRoot(dir)
		if root == "" {
			continue
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			continue
		}
		pkg := "./" + filepath.ToSlash(rel)
		if rel == "." {
			pkg = "."
		}
		if k := root + "\x00" + pkg; !seen[k] {
			seen[k] = true
			out[root] = append(out[root], pkg)
		}
	}
	return out
}

func moduleRoot(dir string) string {
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
