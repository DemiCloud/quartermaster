package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/policy"
)

var spreads = []string{"ordered", "least-used-today", "round-robin"}

// editors is the widget state of the Tiers and Endpoints pages.
type editors struct {
	tiers     ui.List
	members   ui.List // the selected tier's endpoints
	required  ui.Switch
	spread    ui.Combo
	assign    ui.Combo
	endpoints ui.Table
}

func (w *window) initEditors() {
	e := &w.ed
	e.required.Label = "Required before Claude may start a subagent"
	e.required.OnChange = func(on bool) {
		if t := w.selTier(); t >= 0 {
			w.doc.P.Tiers[t].Required, w.doc.Dirty = on, true
			w.commit()
		}
	}
	e.tiers.OnChange = func(int) { e.members.Selected = -1 }
	e.tiers.OnActivate = w.renameTier
	e.tiers.OnEdit = w.renameTier
	e.tiers.OnRemove = w.removeTier
	e.tiers.OnMove = func(from, to int) {
		w.doc.moveTier(from, to)
		w.commit()
	}
	e.members.Selected = -1
	e.members.OnMove = func(from, to int) {
		if t := w.selTier(); t >= 0 {
			w.doc.moveBackend(t, from, to)
			w.commit()
		}
	}
	e.members.OnEdit = func(i int) {
		if t := w.selTier(); t >= 0 && i < len(w.doc.P.Tiers[t].Backends) {
			if k := w.doc.backendIndex(w.doc.P.Tiers[t].Backends[i]); k >= 0 {
				w.editEndpoint(k, "")
			}
		}
	}
	e.members.OnRemove = func(i int) {
		if t := w.selTier(); t >= 0 && i < len(w.doc.P.Tiers[t].Backends) {
			w.doc.unassign(t, w.doc.P.Tiers[t].Backends[i])
			e.members.Selected = -1
			w.commit()
		}
	}
	e.spread.Items = []string{"in order (first that works)", "least used today", "round robin"}
	e.spread.OnChange = func(i int) {
		if t := w.selTier(); t >= 0 && i >= 0 {
			s := spreads[i]
			if i == 0 {
				s = ""
			}
			w.doc.P.Tiers[t].Spread, w.doc.Dirty = s, true
			w.commit()
		}
	}
	e.assign.Placeholder = "Choose an endpoint"
	e.assign.Selected = -1
	e.endpoints = ui.Table{
		Columns: []ui.Column{
			{Title: "Name", Width: 160}, {Title: "Type", Width: 100}, {Title: "Model", Width: 260},
			{Title: "URL", Width: 300}, {Title: "Used by tiers", Width: 200},
		},
		Len: func() int {
			if w.doc == nil {
				return 0
			}
			return len(w.doc.P.Backends)
		},
		Cell: func(r, c int) string {
			b := w.doc.P.Backends[r]
			return [5]string{b.Name, b.Class, dash(b.Model), dash(b.URL), dash(strings.Join(w.doc.usedBy(b.Name), ", "))}[c]
		},
		Key:         func(r int) string { return w.doc.P.Backends[r].Name },
		Placeholder: "No endpoints",
		OnActivate:  func(r int) { w.editEndpoint(r, "") },
		OnMenu: func(r int) []ui.MenuItem {
			return []ui.MenuItem{
				{Label: "&Edit...", Do: func() { w.editEndpoint(r, "") }},
				{Label: "&Remove...", Do: func() { w.removeEndpoint(r) }},
			}
		},
	}
}

// setDoc shows a freshly read ladder, unless there are unsaved edits.
func (w *window) setDoc(d *ladderDoc, problem string) {
	if w.doc != nil && w.doc.Dirty {
		return
	}
	w.doc, w.docErr, w.saveErr = d, problem, ""
	w.ed.endpoints.Refresh()
}

func (w *window) selTier() int {
	if w.doc == nil || w.ed.tiers.Selected < 0 || w.ed.tiers.Selected >= len(w.doc.P.Tiers) {
		return -1
	}
	return w.ed.tiers.Selected
}

// commit writes the ladder right after an edit. A ladder that is not valid yet,
// such as one with a new empty tier, stays a draft until it is.
func (w *window) commit() {
	if w.doc == nil || !w.doc.Dirty {
		return
	}
	w.saveErr = ""
	switch err := w.doc.save(w.tgt.State, time.Now()); {
	case errors.Is(err, errChanged):
		w.revertDoc()
		w.app.Alert("Ladder reloaded", err.Error()+". Make your change again.")
		return
	case err != nil:
		w.saveErr = err.Error()
	}
	w.stale = w.scanning // a scan already running read the old file
	w.regroup()
}

func (w *window) revertDoc() {
	w.doc = nil
	d, err := loadLadder(w.tgt.Ladder)
	if err != nil {
		w.setDoc(nil, err.Error())
		return
	}
	w.setDoc(d, "")
}

// text draws wrapped text and returns the y below it.
func text(c *ui.Canvas, s string, x, y, width int32, col ui.RGBA) int32 {
	for _, l := range c.Wrap(s, width, 13) {
		c.Text(l, x, y, 13, false, col)
		y += c.LineHeight(13, false) + c.Rows(2, 0)
	}
	return y
}

type button struct {
	label string
	style ui.ButtonStyle
	fn    func() // nil greys the button
}

// buttons draws a row of buttons.
func buttons(c *ui.Canvas, x, y int32, bs ...button) {
	for _, b := range bs {
		x += c.Button(b.label, x, y, b.style, b.fn) + c.Cols(8, 1)
	}
}

// editorHeader draws what every editor page starts with: the description and
// the save bar. ok is false when there is nothing to edit.
func (w *window) editorHeader(c *ui.Canvas, r ui.Rect, about string) (rest ui.Rect, ok bool) {
	th := c.Theme()
	pad := c.Cols(12, 1)
	x, width := r.X+pad, r.W-2*pad
	rh := c.RowHeight() + c.Rows(10, 0)
	y := r.Y + c.Rows(10, 1)
	if w.doc == nil {
		y = text(c, "Cannot load "+w.tgt.Ladder+": "+w.docErr, x, y, width, th.Error)
		buttons(c, x, y+c.Rows(8, 1), button{"Reload", 0, w.revertDoc})
		return r, false
	}
	y = text(c, about, x, y, width, th.Muted) + c.Rows(6, 0)
	if w.doc.Dirty {
		bx := x + c.Button("Discard changes", x, y, 0, w.revertDoc) + c.Cols(16, 2)
		c.Text(c.Ellipsize("Not saved: "+w.saveErr, r.X+r.W-pad-bx, 13, false), bx, y+c.Rows(6, 0), 13, false, th.Error)
		y += rh + c.Rows(6, 0)
	} else {
		y = text(c, "Changes are saved as you make them, to "+w.doc.Path, x, y, width, th.Faint) + c.Rows(6, 0)
	}
	return ui.Rect{X: x, Y: y, W: width, H: r.Y + r.H - y - pad}, true
}

func (w *window) drawTiers(c *ui.Canvas, r ui.Rect) {
	r, ok := w.editorHeader(c, r, "The ladder: Claude is offered the tiers from top to bottom, cheapest first. Each tier holds one or more endpoints (define them on the Endpoints tab).")
	if !ok {
		return
	}
	e, th := &w.ed, c.Theme()
	rh := c.RowHeight() + c.Rows(10, 0)
	lw := min(c.Cols(360, 34), r.W/2)
	e.tiers.Items = e.tiers.Items[:0]
	for i, t := range w.doc.P.Tiers {
		s := fmt.Sprintf("%d. %s", i+1, t.Name)
		if len(t.Backends) == 0 {
			s += "  (no endpoint)"
		}
		e.tiers.Items = append(e.tiers.Items, s)
	}
	e.tiers.Selected = max(0, min(e.tiers.Selected, len(e.tiers.Items)-1))
	e.tiers.Draw(c, ui.Rect{X: r.X, Y: r.Y, W: lw, H: r.H - rh})
	buttons(c, r.X, r.Y+r.H-rh+c.Rows(6, 0), button{"Add tier", ui.ButtonAccent, w.addTier})
	t := w.selTier()
	if t < 0 {
		return
	}

	tier := w.doc.P.Tiers[t]
	x := r.X + lw + c.Cols(24, 2)
	width := r.X + r.W - x
	y := r.Y
	c.Text("Tier: "+tier.Name, x, y, 18, true, th.Text)
	y += rh + c.Rows(4, 0)
	e.required.On = tier.Required // Set would call OnChange
	e.required.Draw(c, x, y)
	y += rh
	c.Text("Pick endpoint", x, y+c.Rows(6, 0), 13, false, th.Muted)
	e.spread.Selected = max(0, slices.Index(spreads, tier.Spread))
	e.spread.Draw(c, x+c.Cols(120, 15), y, min(c.Cols(260, 30), width-c.Cols(120, 15)))
	y += rh + c.Rows(10, 0)
	c.Text("Endpoints in this tier", x, y, 14, true, th.Text)
	y += rh
	if len(tier.Backends) == 0 {
		y = text(c, "None yet. Assign at least one, or the ladder is not saved.", x, y, width, th.Error) + c.Rows(6, 0)
	}
	e.members.Items = e.members.Items[:0]
	for _, name := range tier.Backends {
		desc := name
		if k := w.doc.backendIndex(name); k >= 0 {
			b := w.doc.P.Backends[k]
			desc = fmt.Sprintf("%s  (%s %s)", name, b.Class, b.Model)
		}
		e.members.Items = append(e.members.Items, desc)
	}
	if n := len(tier.Backends); n > 0 {
		h := max(c.RowHeight(), min(int32(n)*c.RowHeight()+2, r.Y+r.H-y-rh-c.Rows(10, 0)))
		e.members.Draw(c, ui.Rect{X: x, Y: y, W: width, H: h})
		y += h
	}
	y += c.Rows(10, 0)
	var free []string
	for _, b := range w.doc.P.Backends {
		if !slices.Contains(tier.Backends, b.Name) {
			free = append(free, b.Name)
		}
	}
	e.assign.Items = free
	if e.assign.Selected >= len(free) {
		e.assign.Selected = -1
	}
	cw := min(c.Cols(260, 30), width/2)
	e.assign.Draw(c, x, y, cw)
	var add func()
	if s := e.assign.Selected; s >= 0 && s < len(free) {
		add = func() {
			w.doc.assign(t, free[s])
			w.commit()
			e.assign.Selected = -1
		}
	}
	buttons(c, x+cw+c.Cols(8, 1), y, button{"Assign to tier", 0, add}, button{"New endpoint...", 0, func() { w.editEndpoint(-1, tier.Name) }})
}

// askName prompts for a name; apply's error keeps the dialog open.
func (w *window) askName(title, note, value string, apply func(string) error) {
	f := &ui.Field{Text: value, Placeholder: "Name"}
	body := &formBody{rows: []formRow{{label: "Name", field: f}}, note: note}
	d := &ui.Dialog{Title: title, Body: body, BodySize: ui.Size{W: 460, H: 150}}
	d.Right = []ui.DialogButton{
		{Label: "Cancel", Cancel: true},
		{Label: "OK", Default: true, Keep: true, Do: func() {
			if err := apply(f.Text); err != nil {
				body.err = err.Error()
				return
			}
			w.app.Post(d.Close)
		}},
	}
	d.Open(w.app)
	w.app.Focus(f)
}

func (w *window) addTier() {
	w.askName("Add tier", "The new tier goes at the bottom; move it and assign endpoints afterwards.", "", func(name string) error {
		if err := w.doc.addTier(name); err != nil {
			return err
		}
		w.ed.tiers.Selected = len(w.doc.P.Tiers) - 1
		w.commit()
		return nil
	})
}

func (w *window) renameTier(i int) {
	old := w.doc.P.Tiers[i].Name
	w.askName("Rename tier "+old, "Scripts that record attempts under \""+old+"\" must be updated to the new name.", old, func(name string) error {
		if i >= len(w.doc.P.Tiers) {
			return nil
		}
		if err := w.doc.renameTier(i, name); err != nil {
			return err
		}
		w.commit()
		return nil
	})
}

func (w *window) removeTier(i int) {
	name := w.doc.P.Tiers[i].Name
	w.app.ConfirmDanger("Remove tier", "Remove tier \""+name+"\" from the ladder? Its endpoints stay defined.", "Remove", func() {
		if j := w.doc.tierIndex(name); j >= 0 {
			w.doc.removeTier(j)
			w.commit()
		}
	})
}

func (w *window) removeEndpoint(i int) {
	name := w.doc.P.Backends[i].Name
	msg := "Remove endpoint \"" + name + "\"?"
	if used := w.doc.usedBy(name); len(used) > 0 {
		msg += " It is also taken out of: " + strings.Join(used, ", ") + "."
	}
	w.app.ConfirmDanger("Remove endpoint", msg, "Remove", func() {
		if j := w.doc.backendIndex(name); j >= 0 {
			w.doc.removeBackend(j)
			w.commit()
			w.ed.endpoints.Refresh()
		}
	})
}

type formRow struct {
	label string
	field *ui.Field
	combo *ui.Combo
}

type check struct {
	label string
	on    *bool
}

// formBody is a dialog body of labelled inputs and checkboxes.
type formBody struct {
	rows      []formRow
	checks    []check
	note, err string
}

func (f *formBody) Draw(c *ui.Canvas, r ui.Rect) {
	th := c.Theme()
	rh := c.RowHeight() + c.Rows(10, 0)
	lw := c.Cols(130, 16)
	y := r.Y
	for _, row := range f.rows {
		c.Text(row.label, r.X, y+c.Rows(6, 0), 13, false, th.Muted)
		if row.field != nil {
			row.field.Draw(c, r.X+lw, y, r.W-lw)
		}
		y += rh
	}
	// Combos draw after the fields so their lists open on top.
	for i, row := range f.rows {
		if row.combo != nil {
			row.combo.Draw(c, r.X+lw, r.Y+int32(i)*rh, r.W-lw)
		}
	}
	x := r.X
	for i := range f.checks {
		ck := f.checks[i]
		if x > r.X && x+c.TextWidth(ck.label, 13, false)+c.Cols(40, 5) > r.X+r.W {
			x, y = r.X+lw, y+rh
		}
		x += c.Checkbox(x, y+c.Rows(4, 0), *ck.on, ck.label, func() { *ck.on = !*ck.on }) + c.Cols(14, 2)
	}
	if len(f.checks) > 0 {
		y += rh
	}
	if f.note != "" {
		y = text(c, f.note, r.X, y+c.Rows(4, 0), r.W, th.Muted)
	}
	if f.err != "" {
		text(c, f.err, r.X, y+c.Rows(4, 0), r.W, th.Error)
	}
}

func (f *formBody) Event(e ui.Event) bool {
	for _, row := range f.rows {
		if row.combo != nil && row.combo.Event(e) {
			return true
		}
	}
	return false
}

// editEndpoint adds (i < 0) or edits an endpoint. A new one is assigned to
// the tier named into, if any; membership is otherwise managed on Tiers only.
func (w *window) editEndpoint(i int, into string) {
	if w.doc == nil {
		return
	}
	var b policy.Backend
	title, old := "New endpoint", ""
	if i >= 0 {
		b = w.doc.P.Backends[i]
		title, old = "Endpoint "+b.Name, b.Name
	}
	classes := policy.Classes()
	slices.Sort(classes)
	class := &ui.Combo{Items: classes, Selected: max(0, slices.Index(classes, b.Class))}
	field := func(v, hint string) *ui.Field { return &ui.Field{Text: v, Placeholder: hint} }
	name := field(b.Name, "a name you choose")
	url := field(b.URL, "http://localhost:11434 or an API base URL")
	model := field(b.Model, "model id")
	cred := field(b.Credential, "store:NAME, env:NAME or cmd:COMMAND (never the key itself)")
	account := field(b.Account, "cloudflare only: store:NAME or env:NAME")
	public := b.PublicOnly
	body := &formBody{
		rows: []formRow{
			{label: "Name", field: name}, {label: "Type", combo: class}, {label: "URL", field: url},
			{label: "Model", field: model}, {label: "API key ref", field: cred}, {label: "Account ref", field: account},
		},
		checks: []check{{"Public code only (never send private repositories here)", &public}},
		note:   "ollama needs URL and model; openai and llamacpp need URL; cloudflare needs model, key and account; claude needs model (haiku, sonnet, ...).",
	}
	d := &ui.Dialog{Title: title, Body: body, BodySize: ui.Size{W: 720, H: 380}}
	d.Right = []ui.DialogButton{
		{Label: "Cancel", Cancel: true},
		{Label: "OK", Default: true, Keep: true, Do: func() {
			nb := policy.Backend{
				Name: name.Text, Class: classes[class.Selected], URL: strings.TrimSpace(url.Text), Model: strings.TrimSpace(model.Text),
				Credential: strings.TrimSpace(cred.Text), Account: strings.TrimSpace(account.Text), PublicOnly: public,
			}
			if err := w.doc.putBackend(w.doc.backendIndex(old), nb); err != nil {
				body.err = err.Error()
				return
			}
			if t := w.doc.tierIndex(into); t >= 0 {
				w.doc.assign(t, strings.TrimSpace(nb.Name))
			}
			w.commit()
			w.ed.endpoints.Refresh()
			w.app.Post(d.Close)
		}},
	}
	d.Open(w.app)
}

func (w *window) drawEndpoints(c *ui.Canvas, r ui.Rect) {
	r, ok := w.editorHeader(c, r, "Endpoints are the places work can be sent: a local model server, a hosted API, or a Claude model. Add them here, then assign them on the Delegation Ladder tab.")
	if !ok {
		return
	}
	t := &w.ed.endpoints
	rh := c.RowHeight() + c.Rows(10, 0)
	var edit, remove func()
	if len(t.Selected()) > 0 {
		i := t.Cursor()
		edit, remove = func() { w.editEndpoint(i, "") }, func() { w.removeEndpoint(i) }
	}
	buttons(c, r.X, r.Y, button{"Add endpoint", ui.ButtonAccent, func() { w.editEndpoint(-1, "") }}, button{"Edit", 0, edit}, button{"Remove", ui.ButtonDanger, remove})
	t.Draw(c, ui.Rect{X: r.X, Y: r.Y + rh, W: r.W, H: r.H - rh})
}

// editorEvent routes input on the Tiers (tab 1) and Endpoints pages.
func (w *window) editorEvent(tab int, e ui.Event) bool {
	if w.doc == nil {
		return false
	}
	if tab == tabEndpoints {
		return w.ed.endpoints.Event(e)
	}
	if w.ed.spread.Event(e) || w.ed.assign.Event(e) || w.ed.required.Event(e) {
		return true
	}
	// Both lists see every event: a click in one takes the keyboard from the other.
	tiers := w.ed.tiers.Event(e)
	members := w.ed.members.Event(e)
	return tiers || members
}
