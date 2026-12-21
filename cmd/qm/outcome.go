package main

import (
	"fmt"
	"io"

	"github.com/demicloud/quartermaster/internal/dlog"
)

// recordOutcome logs how a delegation turned out. The id must belong to a
// logged run and the outcome must be one dlog knows; a later report for the
// same id overrides an earlier one.
func recordOutcome(logPath, id, outcome string) error {
	if !dlog.ValidOutcome(outcome) {
		return fmt.Errorf("outcome must be %s, %s or %s", dlog.Accepted, dlog.Reworked, dlog.Rejected)
	}
	ev, err := dlog.ReadAll(logPath)
	if err != nil {
		return err
	}
	if !dlog.HasID(ev, id) {
		return fmt.Errorf("unknown delegation id %q", id)
	}
	return dlog.Append(logPath, dlog.Event{ID: id, Outcome: outcome})
}

func runOutcome(args []string, out, errw io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(out, "qm outcome - record how a delegation turned out")
		fmt.Fprintln(out, "usage: qm outcome ID accepted|reworked|rejected")
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintln(errw, "usage: qm outcome ID accepted|reworked|rejected")
		return 2
	}
	if err := recordOutcome(dlog.DefaultPath(), args[0], args[1]); err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	return 0
}
