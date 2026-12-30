package main

import (
	"cmp"
	"slices"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/policy"
)

// otherStep collects the calls that belong to no tier of the ladder.
const otherStep = "other"

// stepColors tells the ladder's steps apart, in ladder order: the dataviz
// skill's validated categorical slots for dark surfaces.
var stepColors = []ui.RGBA{
	{R: 0x33, G: 0x8c, B: 0xed, A: 255}, {R: 0xe7, G: 0x66, B: 0x24, A: 255},
	{R: 0x00, G: 0xa8, B: 0x88, A: 255}, {R: 0xd2, G: 0x8e, B: 0x05, A: 255},
	{R: 0xe2, G: 0x4d, B: 0x8b, A: 255}, {R: 0x0a, G: 0xac, B: 0x23, A: 255},
	{R: 0x98, G: 0x87, B: 0xef, A: 255}, {R: 0xeb, G: 0x62, B: 0x63, A: 255},
}

// stepColor is the colour of the i-th tier; grey past the palette or for no tier.
func stepColor(i int) ui.RGBA {
	if i < 0 || i >= len(stepColors) {
		return grey
	}
	return stepColors[i]
}

// claudeStep names the step that joins neighbouring Claude tiers.
const claudeStep = "claude"

// step is one rung of the ladder as the Overview shows and charts it.
type step struct {
	name  string
	tiers []policy.Tier
}

// ladderSteps is the ladder in the order it is tried. Neighbouring tiers that
// only call Claude models are one step: they differ by model, not by kind.
func ladderSteps(p policy.Policy) []step {
	claudeOnly := func(t policy.Tier) bool {
		return len(t.Backends) > 0 && !slices.ContainsFunc(t.Backends, func(n string) bool {
			return !slices.ContainsFunc(p.Backends, func(b policy.Backend) bool { return b.Name == n && b.Class == "claude" })
		})
	}
	taken := slices.ContainsFunc(p.Tiers, func(t policy.Tier) bool { return t.Name == claudeStep })
	var out []step
	for i, t := range p.Tiers {
		if n := len(out); n > 0 && !taken && claudeOnly(t) && claudeOnly(p.Tiers[i-1]) {
			out[n-1].name = claudeStep
			out[n-1].tiers = append(out[n-1].tiers, t)
			continue
		}
		out = append(out, step{name: t.Name, tiers: []policy.Tier{t}})
	}
	return out
}

// stepOf is the ladder tier a logged call belongs to. The log names what was
// called: a tier, an endpoint, a provider or "claude-sub".
func stepOf(e dlog.Event, p policy.Policy) string {
	holding := func(match func(policy.Backend) bool) string {
		for _, t := range p.Tiers {
			for _, b := range p.Backends {
				if slices.Contains(t.Backends, b.Name) && match(b) {
					return t.Name
				}
			}
		}
		return ""
	}
	if slices.ContainsFunc(p.Tiers, func(t policy.Tier) bool { return t.Name == e.Tier }) {
		return e.Tier
	}
	return cmp.Or(
		holding(func(b policy.Backend) bool { return b.Name == e.Tier }),
		holding(func(b policy.Backend) bool { return e.Model != "" && b.Model == e.Model }),
		holding(func(b policy.Backend) bool { return b.Class == e.Tier }),
		otherStep,
	)
}

// byStep copies the events with each one's tier replaced by its ladder step.
func byStep(ev []dlog.Event, p policy.Policy) []dlog.Event {
	out := slices.Clone(ev)
	for i := range out {
		out[i].Tier = stepOf(out[i], p)
	}
	return out
}

// regroup redoes what depends on both the log and the ladder.
func (w *window) regroup() {
	ev, order := w.ev, []string(nil)
	if w.doc != nil {
		ev = byStep(ev, w.doc.P)
		for _, s := range ladderSteps(w.doc.P) {
			order = append(order, s.name)
			for _, t := range s.tiers {
				for i := range ev {
					if ev[i].Tier == t.Name {
						ev[i].Tier = s.name
					}
				}
			}
		}
	}
	w.steps = tierRows(ev)
	at := func(r tierRow) int {
		if i := slices.Index(order, r.Tier); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(w.steps, func(a, b tierRow) int { return at(a) - at(b) })
	w.charts.set(w.steps, order, w.sups, ev, w.loaded)
}
