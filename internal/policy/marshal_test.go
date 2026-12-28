package policy

import (
	"bytes"
	"reflect"
	"testing"
)

func TestMarshalRoundTrip(t *testing.T) {
	custom := Default()
	custom.Ladder.ExemptAgents = []string{}
	custom.Ladder.BaselineIn, custom.Ladder.BaselineOut = 0.1, 0.5
	custom.Escalation.RequireCheck = false
	custom.Tiers[0].Window = Duration(90e9)
	for _, tc := range []struct {
		name string
		p    Policy
	}{{"default", Default()}, {"non-default zero values", custom}} {
		b, err := Marshal(tc.p)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, err := Parse(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v\n%s", tc.name, err, b)
		}
		again, err := Marshal(got)
		if err != nil || !bytes.Equal(b, again) {
			t.Errorf("%s: not stable (%v):\n%s\n---\n%s", tc.name, err, b, again)
		}
		if got.Escalation != tc.p.Escalation || got.Ladder.BaselineOut != tc.p.Ladder.BaselineOut ||
			len(got.Ladder.ExemptAgents) != len(tc.p.Ladder.ExemptAgents) || !reflect.DeepEqual(got.Backends, tc.p.Backends) {
			t.Errorf("%s: changed on round trip:\n%s", tc.name, b)
		}
	}
}

func TestMarshalRefuses(t *testing.T) {
	noTiers := Default()
	noTiers.Tiers = nil
	bad := Default()
	bad.Tiers[0].Backends = nil
	for name, p := range map[string]Policy{"no tiers": noTiers, "tier without endpoint": bad} {
		if _, err := Marshal(p); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
