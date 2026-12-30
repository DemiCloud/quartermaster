package main

import (
	"fmt"
	"strconv"

	"github.com/DemiCloud/DemiGlass/ui"
)

var (
	costFree   = ui.RGBA{R: 76, G: 168, B: 100, A: 255}
	costClaude = ui.RGBA{R: 224, G: 142, B: 52, A: 255}
	costFailed = ui.RGBA{R: 220, G: 90, B: 90, A: 255}
)

// stage is one tier as the Overview shows it.
type stage struct {
	name      string
	cost      string  // "Free", "Uses Claude quota" or a mix
	color     ui.RGBA // of the cost
	tag       ui.RGBA // of the step, as in the daily chart
	endpoints []stageEndpoint
	required  bool
	ok        int
	failed    int
}

type stageEndpoint struct{ name, model string }

// stages is the ladder in the order it is tried, with each tier's recent results.
func (w *window) stages() []stage {
	if w.doc == nil {
		return nil
	}
	p := w.doc.P
	var out []stage
	for i, t := range p.Tiers {
		s := stage{tag: stepColor(i), name: t.Name, required: t.Required, cost: "Free", color: costFree}
		switch w.paidBy(t.Name) {
		case "yes":
			s.cost, s.color = "Uses Claude quota", costClaude
		case "partly":
			s.cost, s.color = "Partly Claude quota", costClaude
		}
		for _, n := range t.Backends {
			e := stageEndpoint{name: n}
			if k := w.doc.backendIndex(n); k >= 0 {
				e.model = p.Backends[k].Model
			}
			s.endpoints = append(s.endpoints, e)
		}
		for _, r := range w.steps {
			if r.Tier == t.Name {
				s.ok, s.failed = r.Calls-r.Failures, r.Failures
			}
		}
		out = append(out, s)
	}
	return out
}

// drawLadder draws the tiers as numbered columns, left to right, wrapping
// when they do not fit, and returns their height.
func drawLadder(c *ui.Canvas, stages []stage, x, y, width int32) int32 {
	if len(stages) == 0 {
		return 0
	}
	th := c.Theme()
	pad, arrow := c.Cols(10, 1), c.Cols(24, 3)
	lh := c.LineHeight(13, false) + c.Rows(3, 0)
	strip := c.Rows(4, 0)

	cols := min(len(stages), max(1, int((width+arrow)/(c.Cols(190, 22)+arrow))))
	cw := (width - int32(cols-1)*arrow) / int32(cols)
	most := 1
	for _, s := range stages {
		most = max(most, len(s.endpoints))
	}
	// Title, cost, the endpoints at two lines each, results and the note.
	h := strip + 2*pad + lh*int32(2+2*most+2) + 2*c.Rows(8, 0)

	for i, s := range stages {
		cx := x + int32(i%cols)*(cw+arrow)
		cy := y + int32(i/cols)*(h+c.Rows(10, 0))
		if i%cols > 0 {
			c.Text("→", cx-arrow+(arrow-c.TextWidth("→", 13, true))/2, cy+h/2-lh/2, 13, true, th.Muted)
		}
		c.Fill(ui.Rect{X: cx, Y: cy, W: cw, H: h}, th.Surface)
		c.Fill(ui.Rect{X: cx, Y: cy, W: cw, H: strip}, s.tag)
		in := cw - 2*pad
		ty := cy + strip + pad
		line := func(text string, bold bool, col ui.RGBA) {
			c.Text(c.Ellipsize(text, in, 13, bold), cx+pad, ty, 13, bold, col)
			ty += lh
		}
		line(strconv.Itoa(i+1)+".  "+s.name, true, th.Text)
		line(s.cost, false, s.color)
		ty += c.Rows(8, 0)
		for _, e := range s.endpoints {
			line(e.name, false, th.Text)
			line(e.model, false, th.Muted)
		}
		if len(s.endpoints) == 0 {
			line("No endpoints", false, th.Muted)
		}

		ty = cy + h - pad - 2*lh
		switch {
		case s.ok+s.failed == 0:
			line("Not used in 14 days", false, th.Muted)
		case s.failed == 0:
			line(fmt.Sprintf("%d succeeded", s.ok), false, th.Text)
		default:
			line(fmt.Sprintf("%d succeeded, %d failed", s.ok, s.failed), false, costFailed)
		}
		if s.required {
			line("Must try before subagents", false, th.Muted)
		}
	}
	rows := int32((len(stages) + cols - 1) / cols)
	return rows*h + (rows-1)*c.Rows(10, 0)
}
