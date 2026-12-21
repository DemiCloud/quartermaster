package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/kaggle"
)

// kaggleCLI runs the kaggle command line tool and returns its stdout.
func kaggleCLI(args ...string) (string, error) {
	cmd := exec.Command("kaggle", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("kaggle %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func runBatch(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("batch", pflag.ContinueOnError)
	fs.SetOutput(errw)
	gpu := fs.Bool("gpu", false, "request a GPU kernel")
	internet := fs.Bool("internet", false, "enable internet access")
	data := fs.String("data", "", "upload `DIR` as a private dataset and attach it")
	outDir := fs.StringP("out", "o", "", "output `DIR` (default ./kaggle-out/SLUG)")
	timeout := fs.IntP("timeout", "t", 3600, "max `SECS` to wait")
	dry := fs.Bool("dry-run", false, "stage the files and print the commands; call nothing")
	fs.Usage = func() {
		fmt.Fprintln(errw, "qm batch - run a Python script on a free Kaggle kernel")
		fmt.Fprintln(errw, "usage: qm batch [flags] SCRIPT.py")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	script, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	start := time.Now()
	user := "dryrun"
	if !*dry {
		view, err := kaggleCLI("config", "view")
		if err == nil {
			user, err = kaggle.Username(view)
		}
		if err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 2
		}
	}
	spec := kaggle.Spec{User: user, Slug: kaggle.Slug(script, start), GPU: *gpu, Internet: *internet, DataDir: *data}
	dir, err := os.MkdirTemp("", "qm-batch-")
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	if !*dry {
		defer os.RemoveAll(dir)
	}
	if err := kaggle.Stage(dir, script, spec); err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	dest := *outDir
	if dest == "" {
		dest = filepath.Join(".", "kaggle-out", spec.Slug)
	}
	kid := spec.KernelID()
	if *dry {
		fmt.Fprintln(out, "staged:", dir)
		if spec.DatasetSlug() != "" {
			fmt.Fprintf(out, "kaggle datasets create -p %s -m %s\n", filepath.Join(dir, "data"), filepath.Join(dir, "dataset-metadata.json"))
		}
		fmt.Fprintf(out, "kaggle kernels push -p %s\n", dir)
		fmt.Fprintf(out, "kaggle kernels status %s (every 20s, up to %ds)\n", kid, *timeout)
		fmt.Fprintf(out, "kaggle kernels output %s -p %s\n", kid, dest)
		return 0
	}

	ok := runKernel(spec, dir, dest, time.Duration(*timeout)*time.Second, out, errw)
	cwd, _ := os.Getwd()
	ev := dlog.Event{TS: time.Now().Unix(), Tier: "kaggle", Cmd: "run", CWD: filepath.Base(cwd), ID: newID(), Secs: time.Since(start).Seconds()}
	if !ok {
		no := false
		ev.OK = &no
	}
	_ = dlog.Append(dlog.DefaultPath(), ev)
	if !ok {
		return 1
	}
	return 0
}

// runKernel pushes the staged kernel, waits for it and fetches its output.
func runKernel(spec kaggle.Spec, dir, dest string, wait time.Duration, out, errw io.Writer) bool {
	kid := spec.KernelID()
	fail := func(err error) bool {
		fmt.Fprintln(errw, "qm:", err)
		return false
	}
	if spec.DatasetSlug() != "" {
		if _, err := kaggleCLI("datasets", "create", "-p", filepath.Join(dir, "data"), "-m", filepath.Join(dir, "dataset-metadata.json")); err != nil {
			return fail(err)
		}
	}
	if _, err := kaggleCLI("kernels", "push", "-p", dir); err != nil {
		return fail(err)
	}
	state := kaggle.Running
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(20 * time.Second) {
		st, err := kaggleCLI("kernels", "status", kid)
		if err != nil {
			return fail(err)
		}
		if state = kaggle.ParseStatus(st); state != kaggle.Running {
			break
		}
	}
	if state != kaggle.Complete {
		return fail(fmt.Errorf("kernel %s did not complete (timeout or error)", kid))
	}
	if _, err := kaggleCLI("kernels", "output", kid, "-p", dest); err != nil {
		return fail(err)
	}
	fmt.Fprintln(out, dest)
	names, _ := filepath.Glob(filepath.Join(dest, "*.log"))
	sort.Strings(names)
	if len(names) > 0 {
		if b, err := os.ReadFile(names[0]); err == nil {
			lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
			if len(lines) > 20 {
				lines = lines[len(lines)-20:]
			}
			fmt.Fprintf(out, "--- last %d lines of %s ---\n%s\n", len(lines), filepath.Base(names[0]), strings.Join(lines, "\n"))
		}
	}
	return true
}
