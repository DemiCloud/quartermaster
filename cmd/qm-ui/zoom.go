package main

import (
	"cmp"
	"slices"
	"time"

	"github.com/demicloud/quartermaster/internal/dlog"
)

// dayItems totals one charted day by ladder step and by what the log names,
// in ladder order: what a zoomed day shows one bar each.
func dayItems(ev []dlog.Event, order []string, day int, now time.Time) (labels []string, ok, failed []float64) {
	type item struct{ step, what string }
	want := firstDay(now).AddDate(0, 0, day).Format(time.DateOnly)
	n := map[item][2]float64{}
	for _, e := range ev {
		if e.Hook != "" || e.Outcome != "" || e.Skipped != "" || time.Unix(e.TS, 0).In(now.Location()).Format(time.DateOnly) != want {
			continue
		}
		k := item{e.Tier, cmp.Or(e.Model, e.Tier)}
		v := n[k]
		if e.Failed() {
			v[1]++
		} else {
			v[0]++
		}
		n[k] = v
	}
	at := func(k item) int {
		if i := slices.Index(order, k.step); i >= 0 {
			return i
		}
		return len(order)
	}
	var items []item
	for k := range n {
		items = append(items, k)
	}
	slices.SortFunc(items, func(a, b item) int { return cmp.Or(at(a)-at(b), cmp.Compare(a.what, b.what)) })
	for _, k := range items {
		labels = append(labels, k.step+": "+k.what)
		ok = append(ok, n[k][0])
		failed = append(failed, n[k][1])
	}
	return labels, ok, failed
}
