package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/spf13/pflag"

	"github.com/demicloud/quartermaster/internal/dlog"
)

const outcomeUsage = "usage: qm outcome [--check CMD [--check-by WHO]] ID accepted|reworked|rejected"

// recordOutcome logs how a delegation turned out. The id must belong to a
// logged run and the outcome must be one dlog knows; a later report for the
// same id overrides an earlier one.
func recordOutcome(logPath, id, outcome string) error {
	return recordChecked(logPath, id, outcome, "", "", "")
}

// recordChecked is recordOutcome plus an optional check: check runs in dir via
// sh -c and the event records whether it exited 0, so verified is measured by
// qm and never claimed by the caller. checkBy defaults to preexisting.
func recordChecked(logPath, id, outcome, check, checkBy, dir string) error {
	if !dlog.ValidOutcome(outcome) {
		return fmt.Errorf("outcome must be %s, %s or %s", dlog.Accepted, dlog.Reworked, dlog.Rejected)
	}
	if check == "" && checkBy != "" {
		return fmt.Errorf("--check-by needs --check")
	}
	if check != "" && checkBy == "" {
		checkBy = dlog.CheckPreexisting
	}
	if checkBy != "" && !dlog.ValidCheckBy(checkBy) {
		return fmt.Errorf("check-by must be %s, %s or %s", dlog.CheckPreexisting, dlog.CheckSupervisor, dlog.CheckWorker)
	}
	ev, err := dlog.ReadAll(logPath)
	if err != nil {
		return err
	}
	if !dlog.HasID(ev, id) {
		return fmt.Errorf("unknown delegation id %q", id)
	}
	e := dlog.Event{ID: id, Outcome: outcome, Method: dlog.MethodExplicit}
	if check != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c := exec.CommandContext(ctx, "sh", "-c", check)
		c.Dir = dir
		ok := c.Run() == nil
		e.Verified, e.CheckBy = &ok, checkBy
	}
	return dlog.Append(logPath, e)
}

func runOutcome(args []string, out, errw io.Writer) int {
	fs := pflag.NewFlagSet("outcome", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	check := fs.String("check", "", "command to run; exit 0 marks the outcome verified")
	by := fs.String("check-by", "", "who wrote the check: preexisting|supervisor|worker")
	help := fs.BoolP("help", "h", false, "show help")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(errw, "qm:", err)
		fmt.Fprintln(errw, outcomeUsage)
		return 2
	}
	if *help {
		fmt.Fprintln(out, "qm outcome - record how a delegation turned out")
		fmt.Fprintln(out, outcomeUsage)
		fmt.Fprintln(out, "  --check CMD     run CMD; exit 0 marks the outcome verified")
		fmt.Fprintln(out, "  --check-by WHO  preexisting (default), supervisor or worker")
		return 0
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(errw, outcomeUsage)
		return 2
	}
	if err := recordChecked(dlog.DefaultPath(), fs.Arg(0), fs.Arg(1), *check, *by, ""); err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	return 0
}
