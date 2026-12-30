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
	daily, results, tokens, outcomes, sups, denials ui.BarChart

	zoom  ui.BarChart // one day of daily, for its dialog
	ev    []dlog.Event
	order []string
	now   time.Time
}

// initCharts sets up what does not change with the log.
func (w *window) initCharts() {
	ch := &w.charts
	ch.daily = ui.BarChart{Solid: true, Stacked: true, Columns: true, OnClick: func(i, _ int) { w.openDay(i) }}
	ch.zoom = ui.BarChart{Solid: true, Stacked: true}
	ch.results = ui.BarChart{Solid: true, Stacked: true}
	ch.tokens = ui.BarChart{Solid: true}
	ch.outcomes = ui.BarChart{Solid: true}
	ch.sups = ui.BarChart{Solid: true, Stacked: true}
	ch.denials = ui.BarChart{Solid: true, Stacked: true}
}

// set fills the charts from the tier and supervisor totals and the events.
func (ch *charts) set(tiers []tierRow, order []string, sups []supRow, ev []dlog.Event, now time.Time) {
	labels, byTier := dailyCalls(ev, now)
	ch.ev, ch.order, ch.now = ev, order, now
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
	ch.results.Series = []ui.ChartSeries{{Name: "Completed", Values: ok, Color: green}, {Name: "Failed", Values: failed, Color: red}, {Name: "Skipped", Values: skipped, Color: grey}}
	ch.tokens.Categories = names
	ch.tokens.Series = []ui.ChartSeries{{Name: "Read", Values: in}, {Name: "Written", Values: out, Color: amber}}

	ch.denials.Categories, ch.denials.Series = denials(ev, now)

	var who []string
	var acc, rew, rej, none []float64
	var total [4]float64
	for _, s := range sups {
		name := s.Sup
		if name == "-" {
			name = "(not reported)"
		}
		who = append(who, name)
		n := [4]float64{float64(s.Accepted), float64(s.Reworked), float64(s.Rejected), float64(s.Answered - s.Accepted - s.Reworked - s.Rejected)}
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

// denials counts the charted period's auto mode denials by reason label, with
// one series per tool.
func denials(ev []dlog.Event, now time.Time) (labels []string, series []ui.ChartSeries) {
	since := firstDay(now).Unix()
	var in []dlog.Event
	var tools []string
	for _, e := range ev {
		if e.Verdict != dlog.AutoDenied || e.TS < since {
			continue
		}
		in = append(in, e)
		if !slices.Contains(labels, e.Rule) {
			labels = append(labels, e.Rule)
		}
		if !slices.Contains(tools, e.Tool) {
			tools = append(tools, e.Tool)
		}
	}
	slices.Sort(labels)
	slices.Sort(tools)
	for i, t := range tools {
		s := ui.ChartSeries{Name: t, Values: make([]float64, len(labels)), Color: stepColor(i)}
		for _, e := range in {
			if e.Tool == t {
				s.Values[slices.Index(labels, e.Rule)]++
			}
		}
		series = append(series, s)
	}
	return labels, series
}

// openDay shows day i of the charted period by itself, in a dialog over the
// page. A day with no calls opens nothing.
func (w *window) openDay(i int) {
	ch := &w.charts
	labels, ok, failed := dayItems(ch.ev, ch.order, i, ch.now)
	if len(labels) == 0 {
		return
	}
	ch.zoom.Categories = labels
	ch.zoom.Series = []ui.ChartSeries{{Name: "Completed", Values: ok, Color: green}, {Name: "Failed", Values: failed, Color: red}}
	d := &ui.Dialog{
		Title:    firstDay(ch.now).AddDate(0, 0, i).Format(time.DateOnly),
		BodySize: ui.Size{W: 560, H: int32(len(labels))*30 + 40},
		Body:     chartBody{&ch.zoom},
		Right:    []ui.DialogButton{{Label: "History", Do: func() { w.show(front + len(kinds)) }}, {Label: "Close", Default: true, Cancel: true}},
	}
	d.Open(w.app)
}

// chartBody is a dialog body holding one chart.
type chartBody struct{ b *ui.BarChart }

func (v chartBody) Draw(c *ui.Canvas, r ui.Rect) { v.b.Draw(c, r) }
func (v chartBody) Event(e ui.Event) bool        { return v.b.Event(e) }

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
	for _, b := range []*ui.BarChart{&ch.daily, &ch.results, &ch.tokens, &ch.outcomes, &ch.sups, &ch.denials} {
		if b.Event(e) {
			return true
		}
	}
	return false
}
