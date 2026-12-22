package main

import (
	"path/filepath"
	"testing"

	"github.com/demicloud/quartermaster/internal/dlog"
)

func TestRecordChecked(t *testing.T) {
	tests := []struct {
		name         string
		check, by    string
		wantErr      bool
		wantVerified *bool // nil: no check recorded
		wantBy       string
	}{
		{name: "no check", wantVerified: nil},
		{name: "passing check defaults to preexisting", check: "true", wantVerified: boolp(true), wantBy: dlog.CheckPreexisting},
		{name: "failing check", check: "exit 3", by: dlog.CheckWorker, wantVerified: boolp(false), wantBy: dlog.CheckWorker},
		{name: "by without check", by: dlog.CheckWorker, wantErr: true},
		{name: "unknown author", check: "true", by: "bob", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := dlog.Append(path, dlog.Event{ID: "r1", Tier: "local"}); err != nil {
				t.Fatal(err)
			}
			err := recordChecked(path, "r1", dlog.Accepted, tc.check, tc.by, t.TempDir())
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			ev, _ := dlog.ReadAll(path)
			if tc.wantErr {
				if len(ev) != 1 {
					t.Fatalf("failed call appended %d events", len(ev)-1)
				}
				return
			}
			last := ev[len(ev)-1]
			if (last.Verified == nil) != (tc.wantVerified == nil) || (last.Verified != nil && *last.Verified != *tc.wantVerified) {
				t.Errorf("verified = %v, want %v", last.Verified, tc.wantVerified)
			}
			if last.Method != dlog.MethodExplicit {
				t.Errorf("method = %q, want %q", last.Method, dlog.MethodExplicit)
			}
			if last.CheckBy != tc.wantBy {
				t.Errorf("check_by = %q, want %q", last.CheckBy, tc.wantBy)
			}
		})
	}
}

func boolp(b bool) *bool { return &b }
