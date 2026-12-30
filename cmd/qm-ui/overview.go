package main

import (
	"fmt"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/inventory"
)

// totals sums the tier rows.
func totals(rows []tierRow) (ok, failed, skipped int) {
	for _, r := range rows {
		ok += r.Calls - r.Failures
		failed += r.Failures
		skipped += r.Skips
	}
	return ok, failed, skipped
}

// enabledOf counts the enabled and all items of a kind.
func enabledOf(items []inventory.Item, kind string) (on, all int) {
	for _, it := range kindItems(items, kind) {
		all++
		if it.Enabled {
			on++
		}
	}
	return on, all
}

// attention lists what looks wrong or is switched off.
func (w *window) attention() []string {
	var out []string
	if w.errMsg != "" {
		out = append(out, w.errMsg)
	}
	if w.docErr != "" {
		out = append(out, "Ladder: "+w.docErr)
	}
	if w.doc != nil && w.doc.Dirty {
		out = append(out, "The ladder is not saved: "+w.saveErr)
	}
	if len(w.findings) == 0 {
		out = append(out, "qm has not installed its hooks here (File > Install qm hooks).")
	}
	for _, f := range w.findings {
		if f.Status != "ok" {
			out = append(out, fmt.Sprintf("qm hook %s (%s) is %s in settings.json.", f.Entry.Event, f.Entry.Command, f.Status))
		}
	}
	for _, r := range w.steps {
		if r.Calls > 0 && r.Failures == r.Calls {
			out = append(out, fmt.Sprintf("Every one of the %d calls to %s failed.", r.Calls, r.Tier))
		}
	}
	if on, all := enabledOf(w.items, inventory.Hook); on < all {
		out = append(out, fmt.Sprintf("%d hook(s) are disabled (Config tab, Hooks).", all-on))
	}
	return out
}

// drawOverview draws the summary: headline figures, anything that needs
// attention, the ladder, and the delegation log as charts.
func (w *window) drawOverview(c *ui.Canvas, r ui.Rect) {
	inner := w.scroll.Draw(c, r)
	pad, gap := c.Cols(12, 1), c.Cols(10, 1)
	x, width := inner.X+pad, inner.W-2*pad
	y := inner.Y + pad

	ok, failed, skipped := totals(w.tiers)
	ratio := func(kind string) string {
		on, all := enabledOf(w.items, kind)
		return fmt.Sprintf("%d / %d", on, all)
	}
	sel := func(page int) func() { return func() { w.show(page) } }
	tableTab := func(kind string) func() {
		for i, k := range kinds {
			if k.kind == kind {
				return sel(front + i)
			}
		}
		return nil
	}
	deleg := sel(front + len(kinds))
	tiles := []ui.StatTile{
		{Label: "Completed", Value: fmt.Sprint(ok), Delta: "last 14 days", OnClick: deleg},
		{Label: "Failed", Value: fmt.Sprint(failed), Delta: "last 14 days", OnClick: deleg},
		{Label: "Skipped tiers", Value: fmt.Sprint(skipped), Delta: "last 14 days", OnClick: deleg},
	}
	// section heads one stage of a delegation, explained on hover.
	section := func(title, hint string) {
		c.Text(title, x, y, 18, true, c.Theme().Text)
		c.Tooltip(ui.Rect{X: x, Y: y, W: c.TextWidth(title, 18, true), H: c.LineHeight(18, true)}, hint)
		y += c.LineHeight(18, true) + c.Rows(8, 0)
	}
	lh := c.LineHeight(13, false) + c.Rows(5, 0)
	// card draws a titled card of content height h at x, y and returns its height.
	card := func(title string, x, y, width, h int32, body func(in ui.Rect)) int32 {
		k := &ui.Card{Title: title}
		ch := k.Height(c, h)
		body(k.Draw(c, ui.Rect{X: x, Y: y, W: width, H: ch}))
		return ch + gap
	}
	// chart draws b in a card, or says why there is nothing to draw.
	chart := func(title, none string, x, y, width, h int32, b *ui.BarChart) int32 {
		if empty(b) {
			return card(title, x, y, width, lh, func(in ui.Rect) { c.Text(none, in.X, in.Y, 13, false, c.Theme().Muted) })
		}
		return card(title, x, y, width, h, func(in ui.Rect) { b.Draw(c, in) })
	}
	// flat is the height of a chart of lying bars with a legend.
	flat := func(b *ui.BarChart) int32 {
		lanes := len(b.Series)
		if b.Stacked {
			lanes = 1
		}
		h := int32(len(b.Categories)) * (int32(lanes)*lh + c.Rows(10, 0))
		if len(b.Series) > 1 {
			h += lh + c.Rows(8, 0)
		}
		return h
	}

	if att := w.attention(); len(att) > 0 {
		y += card("Needs attention", x, y, width, int32(len(att))*lh, func(in ui.Rect) {
			for i, l := range att {
				c.Text(c.Ellipsize(l, in.W, 13, false), in.X, in.Y+int32(i)*lh, 13, false, c.Theme().Text)
			}
		})
	}
	c.Text("Delegation ladder", x, y, 13, true, c.Theme().Muted)
	y += lh
	if h := w.drawLadder(c, x, y, width); h > 0 {
		y += h + gap
	} else {
		c.Text("Not loaded.", x, y, 13, false, c.Theme().Muted)
		y += lh + gap
	}

	ch := &w.charts
	section("Execution", "Did the call reach an endpoint and finish?")
	tw := (width - 2*gap) / 3
	th := tiles[0].Height(c)
	for i := range tiles {
		tiles[i].Draw(c, ui.Rect{X: x + int32(i)*(tw+gap), Y: y, W: tw, H: th})
	}
	y += th + gap

	y += chart("Delegations", "Nothing has been delegated in the last 14 days.", x, y, width, c.Rows(190, 10), &ch.daily)

	half := (width - gap) / 2
	right := x + half + gap
	ly, ry := y, y
	ly += chart("Results by ladder step", "No calls yet.", x, ly, half, flat(&ch.results), &ch.results)
	ry += chart("Tokens by ladder step", "No tokens recorded yet.", right, ry, half, flat(&ch.tokens), &ch.tokens)
	y = max(ly, ry)

	section("Evaluation", "Was the returned work accepted, reworked or rejected?")
	ly, ry = y, y
	ly += chart("What became of the work", "No delegation runs yet.", x, ly, half, flat(&ch.outcomes), &ch.outcomes)
	ry += chart("Outcomes by supervisor", "No delegation runs yet.", right, ry, half, flat(&ch.sups), &ch.sups)
	y = max(ly, ry)
	if !empty(&ch.denials) {
		section("Auto mode", "Tool calls Claude Code's auto mode denied, by reason and tool, last 14 days.")
		y += chart("Blocked calls", "", x, y, width, flat(&ch.denials), &ch.denials)
	}
	// Switched-on configuration, one quiet line below the delegation figures.
	bx := x
	for _, k := range []struct{ name, kind string }{{"Hooks", inventory.Hook}, {"Plugins", inventory.Plugin}, {"Skills", inventory.Skill}} {
		bx += c.Button(k.name+" "+ratio(k.kind), bx, y, 0, tableTab(k.kind)) + gap
	}
	y += c.RowHeight() + gap
	c.Text(c.Ellipsize("Log: "+w.tgt.Log, width, 13, false), x, y, 13, false, c.Theme().Muted)
	y += lh

	w.scroll.ContentH = y - inner.Y + pad
	w.scroll.End(c)
}

// paidBy says whether a tier's tokens come out of the Claude quota.
func (w *window) paidBy(tier string) string {
	if tier == "claude-sub" {
		return "yes"
	}
	if w.doc == nil {
		return "?"
	}
	i := w.doc.tierIndex(tier)
	if i < 0 {
		return "?"
	}
	claude, other := 0, 0
	for _, n := range w.doc.P.Tiers[i].Backends {
		if k := w.doc.backendIndex(n); k >= 0 && w.doc.P.Backends[k].Class == "claude" {
			claude++
		} else {
			other++
		}
	}
	switch {
	case other == 0 && claude > 0:
		return "yes"
	case claude == 0:
		return "no"
	}
	return "partly"
}
