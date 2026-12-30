package main

import (
	"slices"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
)

// days is how far back the log is read and charted, today included.
const days = 14

// firstDay is the midnight the charted period starts at.
func firstDay(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d-days+1, 0, 0, 0, 0, now.Location())
}

// dailyCalls counts the delegation calls of each tier on each charted day.
func dailyCalls(ev []dlog.Event, now time.Time) (labels []string, byTier map[string][]float64) {
	at := map[string]int{}
	for i, d := 0, firstDay(now); i < days; i, d = i+1, d.AddDate(0, 0, 1) {
		at[d.Format(time.DateOnly)] = i
		labels = append(labels, d.Format("01-02"))
	}
	byTier = map[string][]float64{}
	for _, e := range ev {
		if e.Hook != "" || e.Outcome != "" || e.Skipped != "" {
			continue
		}
		i, ok := at[time.Unix(e.TS, 0).In(now.Location()).Format(time.DateOnly)]
		if !ok {
			continue
		}
		if byTier[e.Tier] == nil {
			byTier[e.Tier] = make([]float64, days)
		}
		byTier[e.Tier][i]++
	}
	return labels, byTier
}

var (
	green = ui.RGBA{R: 120, G: 210, B: 150, A: 255} // light, to stay apart from red when colour-blind
	amber = ui.RGBA{R: 224, G: 142, B: 52, A: 255}
	red   = ui.RGBA{R: 190, G: 68, B: 72, A: 255}
	grey  = ui.RGBA{R: 128, G: 128, B: 136, A: 255}
)

// charts are the Overview's bar charts, kept between frames.
type charts struct {
	daily, results, tokens, outcomes, sups ui.BarChart

	zoom  ui.BarChart // one day of daily, a bar per thing called
	day   string      // the zoomed day's date; empty when not zoomed
	ev    []dlog.Event
	order []string
	now   time.Time
}

// initCharts sets up what does not change with the log.
func (w *window) initCharts() {
	deleg, sup, outcome := front+len(kinds), front+len(kinds)+1, front+len(kinds)+2
	ch := &w.charts
	ch.daily = ui.BarChart{Solid: true, Stacked: true, Columns: true, OnClick: func(i, _ int) { ch.zoomTo(firstDay(ch.now).AddDate(0, 0, i).Format(time.DateOnly)) }}
	ch.zoom = ui.BarChart{Solid: true, Stacked: true, OnClick: func(int, int) { w.show(deleg) }}
	ch.results = ui.BarChart{Solid: true, Stacked: true, OnClick: func(int, int) { w.show(deleg) }}
	ch.tokens = ui.BarChart{Solid: true, OnClick: func(int, int) { w.show(deleg) }}
	ch.outcomes = ui.BarChart{Solid: true, OnClick: func(int, int) { w.show(outcome) }}
	ch.sups = ui.BarChart{Solid: true, Stacked: true, OnClick: func(int, int) { w.show(sup) }}
}

// set fills the charts from the tier and supervisor totals and the events.
func (ch *charts) set(tiers []tierRow, order []string, sups []supRow, ev []dlog.Event, now time.Time) {
	labels, byTier := dailyCalls(ev, now)
	ch.ev, ch.order, ch.now = ev, order, now
	ch.zoomTo(ch.day)
	ch.daily.Categories, ch.daily.Series = labels, nil
	var names []string
	var ok, failed, skipped, in, out []float64
	for _, r := range tiers {
		names = append(names, r.Tier)
		ok = append(ok, float64(r.Calls-r.Failures))
		failed = append(failed, float64(r.Failures))
		skipped = append(skipped, float64(r.Skips))
		in = append(in, float64(r.Tin))
		out = append(out, float64(r.Tout))
		if v := byTier[r.Tier]; v != nil {
			ch.daily.Series = append(ch.daily.Series, ui.ChartSeries{Name: r.Tier, Values: v, Color: stepColor(slices.Index(order, r.Tier))})
		}
	}
	ch.results.Categories = names
	ch.results.Series = []ui.ChartSeries{{Name: "Succeeded", Values: ok, Color: green}, {Name: "Failed", Values: failed, Color: red}, {Name: "Skipped", Values: skipped, Color: grey}}
	ch.tokens.Categories = names
	ch.tokens.Series = []ui.ChartSeries{{Name: "Read", Values: in}, {Name: "Written", Values: out, Color: amber}}

	var who []string
	var acc, rew, rej, none []float64
	var total [4]float64
	for _, s := range sups {
		name := s.Sup
		if name == "-" {
			name = "(not reported)"
		}
		who = append(who, name)
		n := [4]float64{float64(s.Accepted), float64(s.Reworked), float64(s.Rejected), float64(s.Runs - s.Accepted - s.Reworked - s.Rejected)}
		acc, rew, rej, none = append(acc, n[0]), append(rew, n[1]), append(rej, n[2]), append(none, n[3])
		for i := range total {
			total[i] += n[i]
		}
	}
	ch.sups.Categories = who
	ch.sups.Series = []ui.ChartSeries{{Name: "Accepted", Values: acc, Color: green}, {Name: "Reworked", Values: rew, Color: amber}, {Name: "Rejected", Values: rej, Color: red}, {Name: "Unrated", Values: none, Color: grey}}
	ch.outcomes.Categories = []string{"Accepted", "Reworked", "Rejected", "Unrated"}
	ch.outcomes.Series = []ui.ChartSeries{{Name: "Runs", Values: total[:]}}
}

// zoomTo shows one day by itself; "" goes back to all of them, as does a day
// that has left the charted period.
func (ch *charts) zoomTo(date string) {
	ch.day = ""
	for i := range days {
		if firstDay(ch.now).AddDate(0, 0, i).Format(time.DateOnly) != date {
			continue
		}
		labels, ok, failed := dayItems(ch.ev, ch.order, i, ch.now)
		if len(labels) > 0 {
			ch.day, ch.zoom.Categories = date, labels
			ch.zoom.Series = []ui.ChartSeries{{Name: "Succeeded", Values: ok, Color: green}, {Name: "Failed", Values: failed, Color: red}}
		}
		return
	}
}

// empty reports whether a chart has nothing but zeros.
func empty(b *ui.BarChart) bool {
	for _, s := range b.Series {
		for _, v := range s.Values {
			if v > 0 {
				return false
			}
		}
	}
	return true
}

// event passes e to the charts, which are clickable.
func (ch *charts) event(e ui.Event) bool {
	for _, b := range []*ui.BarChart{&ch.daily, &ch.zoom, &ch.results, &ch.tokens, &ch.outcomes, &ch.sups} {
		if b.Event(e) {
			return true
		}
	}
	return false
}
