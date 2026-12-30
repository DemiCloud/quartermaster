package main

import (
	"fmt"

	"github.com/DemiCloud/DemiGlass/ui"
)

// drawLadder draws the tier names as the rungs of a ladder, in the order they
// are tried, and returns its height. A rung opens its tier; its dot is the
// colour of its step in the charts.
func (w *window) drawLadder(c *ui.Canvas, x, y, width int32) int32 {
	if w.doc == nil {
		return 0
	}
	th := c.Theme()
	rail, gap := c.Cols(4, 1), c.Rows(8, 0)
	rh, lh := c.RowHeight(), c.LineHeight(13, false)
	dot, pad := c.Cols(8, 1), c.Cols(10, 1)
	lw := min(width, c.Cols(260, 32))

	n := 0
	for s, st := range ladderSteps(w.doc.P) {
		for _, t := range st.tiers {
			i := n
			n++
			r := ui.Rect{X: x + rail, Y: y + gap + int32(i)*(rh+gap), W: lw - 2*rail, H: rh}
			fill := th.Surface
			if c.Hovered(r) {
				fill = th.SurfaceHover
			}
			c.Fill(r, fill)
			c.Fill(ui.Rect{X: r.X + pad, Y: r.Y + (rh-dot)/2, W: dot, H: dot}, stepColor(s))
			tx := r.X + 2*pad + dot
			c.Text(c.Ellipsize(fmt.Sprintf("%d. %s", i+1, t.Name), r.X+r.W-pad-tx, 13, false), tx, r.Y+(rh-lh)/2, 13, false, th.Text)
			c.Region(r, "Tier "+t.Name)
			c.HandCursor(r)
			c.OnClick(r, func(bool) { w.showTier(i) })
		}
	}
	if n == 0 {
		return 0
	}
	h := gap + int32(n)*(rh+gap)
	c.Fill(ui.Rect{X: x, Y: y, W: rail, H: h}, th.Line)
	c.Fill(ui.Rect{X: x + lw - rail, Y: y, W: rail, H: h}, th.Line)
	return h
}

// showTier opens the Delegation Ladder tab with tier i selected.
func (w *window) showTier(i int) {
	w.show(tabTiers)
	// The list is filled when drawn; it needs the names to select one now.
	w.ed.tiers.Items = w.ed.tiers.Items[:0]
	for _, t := range w.doc.P.Tiers {
		w.ed.tiers.Items = append(w.ed.tiers.Items, t.Name)
	}
	w.ed.tiers.Select(i)
}
