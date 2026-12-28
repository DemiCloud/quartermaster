package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/policy"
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

// ladderLines is one line per tier: its place, name and endpoints.
func ladderLines(p policy.Policy) []string {
	var out []string
	for i, t := range p.Tiers {
		var eps []string
		for _, n := range t.Backends {
			for _, b := range p.Backends {
				if b.Name == n && b.Model != "" {
					n += " (" + b.Model + ")"
				}
			}
			eps = append(eps, n)
		}
		s := fmt.Sprintf("%d. %s:  %s", i+1, t.Name, strings.Join(eps, ", "))
		if t.Required {
			s += "   [required]"
		}
		out = append(out, s)
	}
	return out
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
		out = append(out, "The ladder has unsaved changes (Tiers tab).")
	}
	for _, f := range w.findings {
		if f.Status != "ok" {
			out = append(out, fmt.Sprintf("qm hook %s (%s) is %s in settings.json.", f.Entry.Event, f.Entry.Command, f.Status))
		}
	}
	for _, r := range w.tiers {
		if r.Calls > 0 && r.Failures == r.Calls {
			out = append(out, fmt.Sprintf("Every one of the %d calls to %s failed.", r.Calls, r.Tier))
		}
	}
	if on, all := enabledOf(w.items, inventory.Hook); on < all {
		out = append(out, fmt.Sprintf("%d hook(s) are disabled (Hooks tab).", all-on))
	}
	return out
}

func (w *window) drawOverview(c *ui.Canvas, r ui.Rect) {
	inner := w.scroll.Draw(c, r)
	pad, gap := c.Cols(12, 1), c.Cols(10, 1)
	x, width := inner.X+pad, inner.W-2*pad
	y := inner.Y + pad

	ok, failed, skipped := totals(w.tiers)
	ntiers, neps := 0, 0
	if w.doc != nil {
		ntiers, neps = len(w.doc.P.Tiers), len(w.doc.P.Backends)
	}
	ratio := func(kind string) string {
		on, all := enabledOf(w.items, kind)
		return fmt.Sprintf("%d / %d", on, all)
	}
	sel := func(tab int) func() { return func() { w.tabs.Select(tab) } }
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
		{Label: "Tiers", Value: fmt.Sprint(ntiers), OnClick: sel(tabTiers)},
		{Label: "Endpoints", Value: fmt.Sprint(neps), OnClick: sel(tabEndpoints)},
		{Label: "Successful delegations", Value: fmt.Sprint(ok), Delta: "last 14 days", OnClick: deleg},
		{Label: "Failed delegations", Value: fmt.Sprint(failed), Delta: "last 14 days", OnClick: deleg},
		{Label: "Skipped tiers", Value: fmt.Sprint(skipped), Delta: "last 14 days", OnClick: deleg},
		{Label: "Hooks enabled", Value: ratio(inventory.Hook), OnClick: tableTab(inventory.Hook)},
		{Label: "Plugins enabled", Value: ratio(inventory.Plugin), OnClick: tableTab(inventory.Plugin)},
		{Label: "Skills enabled", Value: ratio(inventory.Skill), OnClick: tableTab(inventory.Skill)},
	}
	cols := max(1, min(4, int(width/c.Cols(230, 24))))
	tw := (width - int32(cols-1)*gap) / int32(cols)
	th := tiles[2].Height(c)
	for i := range tiles {
		tiles[i].Draw(c, ui.Rect{X: x + int32(i%cols)*(tw+gap), Y: y + int32(i/cols)*(th+gap), W: tw, H: th})
	}
	y += int32((len(tiles)+cols-1)/cols) * (th + gap)

	lh := c.LineHeight(13, false) + c.Rows(5, 0)
	card := func(title string, lines []string, none string, label string, fn func()) {
		if len(lines) == 0 {
			lines = []string{none}
		}
		h := int32(len(lines)) * lh
		if fn != nil {
			h += c.RowHeight() + c.Rows(8, 0)
		}
		k := &ui.Card{Title: title}
		ch := k.Height(c, h)
		in := k.Draw(c, ui.Rect{X: x, Y: y, W: width, H: ch})
		ly := in.Y
		for _, l := range lines {
			c.Text(c.Ellipsize(l, in.W, 13, false), in.X, ly, 13, false, c.Theme().Text)
			ly += lh
		}
		if fn != nil {
			c.Button(label, in.X, ly+c.Rows(4, 0), 0, fn)
		}
		y += ch + gap
	}

	if att := w.attention(); len(att) > 0 {
		card("Needs attention", att, "", "", nil)
	}
	var ladder []string
	if w.doc != nil {
		ladder = ladderLines(w.doc.P)
	}
	card("Ladder (tried top to bottom)", ladder, "Not loaded.", "Edit tiers", sel(tabTiers))
	var by []string
	for _, row := range w.tiers {
		by = append(by, fmt.Sprintf("%s:  %d ok, %d failed, %d skipped;  %d tokens read, %d written;  Claude quota used: %s",
			row.Tier, row.Calls-row.Failures, row.Failures, row.Skips, row.Tin, row.Tout, w.paidBy(row.Tier)))
	}
	card("Delegations by tier, last 14 days", by, "Nothing has been delegated yet.", "Details", deleg)
	ok2 := 0
	for _, f := range w.findings {
		if f.Status == "ok" {
			ok2++
		}
	}
	health := []string{fmt.Sprintf("%d of %d hooks installed by qm are in place.", ok2, len(w.findings))}
	if len(w.findings) == 0 {
		health = []string{"qm has not installed its hooks here (File > Install qm hooks)."}
	}
	card("qm hooks", health, "", "Show hooks", tableTab(inventory.Hook))
	card("Files", []string{
		"Claude Code:  " + w.tgt.Claude,
		"Ladder:       " + policy.DefaultPath(),
		"Log:          " + w.tgt.Log,
		"Backups:      " + filepath.Join(w.tgt.State, "backups"),
	}, "", "", nil)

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
