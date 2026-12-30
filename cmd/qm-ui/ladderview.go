package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/policy"
)

var (
	costFailed = ui.RGBA{R: 220, G: 90, B: 90, A: 255}
	primaryTag = ui.RGBA{R: 38, G: 84, B: 56, A: 255}
)

// stage is one step of the ladder as a card.
type stage struct {
	name     string
	tag      ui.RGBA // of the step, as in the daily chart
	calls    string  // what is called, in one line
	detail   string  // models and rules, shown on hover
	required bool
	ok       int
	failed   int
}

// stages is the ladder in the order it is tried, with each step's recent results.
func (w *window) stages() []stage {
	if w.doc == nil {
		return nil
	}
	p := w.doc.P
	var out []stage
	for i, st := range ladderSteps(p) {
		s := stage{name: st.name, tag: stepColor(i)}
		var names, models []string
		claude := true
		for _, t := range st.tiers {
			s.required = s.required || t.Required
			for _, n := range t.Backends {
				var b policy.Backend
				if k := w.doc.backendIndex(n); k >= 0 {
					b = p.Backends[k]
				}
				claude = claude && b.Class == "claude"
				names = append(names, n)
				if b.Model != "" && !slices.Contains(models, b.Model) {
					models = append(models, b.Model)
				}
			}
		}
		// Claude endpoints are known by their model; the rest by their name.
		if claude {
			names = models
		}
		s.calls = strings.Join(names, " · ")
		cost := "free"
		switch w.paidBy(st.tiers[0].Name) {
		case "yes":
			cost = "uses Claude quota"
		case "partly":
			cost = "partly Claude quota"
		}
		s.detail = strings.Join(append(models, cost), " · ")
		if s.required {
			s.detail += " · must be tried before a subagent"
		}
		for _, r := range w.steps {
			if r.Tier == st.name {
				s.ok, s.failed = r.Calls-r.Failures, r.Failures
			}
		}
		out = append(out, s)
	}
	return out
}

// drawLadder draws the steps as numbered cards, left to right, wrapping when
// they do not fit, and returns their height.
func drawLadder(c *ui.Canvas, stages []stage, x, y, width int32) int32 {
	if len(stages) == 0 {
		return 0
	}
	th := c.Theme()
	pad, arrow := c.Cols(10, 1), c.Cols(24, 3)
	lh := c.LineHeight(13, false) + c.Rows(3, 0)
	big := c.LineHeight(22, true) + c.Rows(2, 0)
	strip, space := c.Rows(4, 0), c.Rows(8, 0)
	_, chip := c.ChipSize("Primary", width, ui.ChipStyle{})

	cols := min(len(stages), max(1, int((width+arrow)/(c.Cols(170, 20)+arrow))))
	cw := (width - int32(cols-1)*arrow) / int32(cols)
	// Badge, name, what is called, the count and its caption.
	h := strip + 2*pad + chip + 3*lh + big + 2*space

	for i, s := range stages {
		cx := x + int32(i%cols)*(cw+arrow)
		cy := y + int32(i/cols)*(h+c.Rows(10, 0))
		if i%cols > 0 {
			c.Text("→", cx-arrow+(arrow-c.TextWidth("→", 13, true))/2, cy+h/2-lh/2, 13, true, th.Muted)
		}
		card := ui.Rect{X: cx, Y: cy, W: cw, H: h}
		c.Fill(card, th.Surface)
		c.Fill(ui.Rect{X: cx, Y: cy, W: cw, H: strip}, s.tag)
		c.Tooltip(card, s.detail)
		in := cw - 2*pad
		ty := cy + strip + pad

		badge, st := fmt.Sprintf("%02d · Fallback", i+1), ui.ChipStyle{}
		if i == 0 {
			badge, st = "01 · Primary", ui.ChipStyle{Fill: primaryTag}
		}
		r := c.Chip(cx+pad, ty, in, badge, st)
		if s.required {
			if rw, _ := c.ChipSize("Required", in, ui.ChipStyle{}); r.W+space+rw <= in {
				c.Chip(cx+cw-pad-rw, ty, rw, "Required", ui.ChipStyle{Text: th.Muted})
			}
		}
		ty += chip + space

		line := func(text string, size float64, bold bool, col ui.RGBA, height int32) {
			c.Text(c.Ellipsize(text, in, size, bold), cx+pad, ty, size, bold, col)
			ty += height
		}
		line(s.name, 13, true, th.Text, lh)
		line(s.calls, 13, false, th.Muted, lh+space)
		count, caption, col := "—", "not used in 14 days", th.Muted
		if s.ok+s.failed > 0 {
			count, caption = fmt.Sprint(s.ok), "succeeded"
		}
		if s.failed > 0 {
			caption, col = fmt.Sprintf("succeeded · %d failed", s.failed), costFailed
		}
		line(count, 22, true, th.Text, big)
		line(caption, 13, false, col, lh)
	}
	rows := int32((len(stages) + cols - 1) / cols)
	return rows*h + (rows-1)*c.Rows(10, 0)
}
