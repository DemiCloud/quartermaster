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

// editors is the widget state of the Delegation Ladder page.
type editors struct {
	tiers    ui.List
	members  ui.List // the selected tier's endpoints
	required ui.Switch
	spread   ui.Combo

	spare     ui.List // endpoints in no tier
	spareName []string
	dropZone  ui.Rect // where the selected tier's endpoints are
	drag      string  // the spare endpoint being dragged
	dragOver  bool
}

func (w *window) initEditors() {
	e := &w.ed
	e.required.Label = "Required"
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
	e.members.OnMove = func(from, to int) {
		if t := w.selTier(); t >= 0 {
			w.doc.moveBackend(t, from, to)
			w.commit()
		}
	}
	// member is the endpoint on row i of the selected tier; -1 for none.
	member := func(i int) int {
		if t := w.selTier(); t >= 0 && i >= 0 && i < len(w.doc.P.Tiers[t].Backends) {
			return w.doc.backendIndex(w.doc.P.Tiers[t].Backends[i])
		}
		return -1
	}
	spare := func(i int) int {
		if i >= 0 && i < len(e.spareName) {
			return w.doc.backendIndex(e.spareName[i])
		}
		return -1
	}
	for _, l := range []struct {
		list     *ui.List
		endpoint func(int) int
	}{{&e.members, member}, {&e.spare, spare}} {
		edit := func(i int) {
			if k := l.endpoint(i); k >= 0 {
				w.editEndpoint(k, "")
			}
		}
		l.list.Selected = -1
		l.list.OnActivate = edit
		l.list.OnEdit = func(i int) {
			if k := l.endpoint(i); k >= 0 {
				w.renameEndpoint(k)
			}
		}
		l.list.OnMenu = func(i int) []ui.MenuItem {
			k := l.endpoint(i)
			if k < 0 {
				return nil
			}
			name := w.doc.P.Backends[k].Name
			items := []ui.MenuItem{{Label: "&Details...", Do: func() { edit(i) }}, {Separator: true}}
			for _, t := range w.doc.P.Tiers {
				if !slices.Contains(t.Backends, name) {
					items = append(items, ui.MenuItem{Label: "Move to " + t.Name, Do: func() { w.moveTo(t.Name, name) }})
				}
			}
			return items
		}
	}
	// Unassigned endpoints have no order; this is for the grip, which says the
	// row can be dragged.
	e.spare.OnMove = func(int, int) {}
	e.spare.OnRemove = func(i int) {
		if k := spare(i); k >= 0 {
			w.removeEndpoint(k)
		}
	}
	e.members.OnRemove = func(i int) {
		if t := w.selTier(); t >= 0 && i < len(w.doc.P.Tiers[t].Backends) {
			w.doc.unassign(t, w.doc.P.Tiers[t].Backends[i])
			e.members.Selected = -1
			w.commit()
		}
	}
	e.spread.Items = []string{"Linear", "Least used", "Round robin"}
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
}

// setDoc shows a freshly read ladder, unless there are unsaved edits.
func (w *window) setDoc(d *ladderDoc, problem string) {
	if w.doc != nil && w.doc.Dirty {
		return
	}
	w.doc, w.docErr, w.saveErr = d, problem, ""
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

// editorHeader draws the unsaved-edit or load-error bar, if any. ok is false
// when there is nothing to edit.
func (w *window) editorHeader(c *ui.Canvas, r ui.Rect) (rest ui.Rect, ok bool) {
	th := c.Theme()
	pad := c.Cols(12, 1)
	x, width := r.X+pad, r.W-2*pad
	y := r.Y + c.Rows(10, 1)
	if w.doc == nil {
		y = text(c, "Cannot load "+w.tgt.Ladder+": "+w.docErr, x, y, width, th.Error)
		buttons(c, x, y+c.Rows(8, 1), button{"Reload", 0, w.revertDoc})
		return r, false
	}
	if w.doc.Dirty {
		bx := x + c.Button("Discard changes", x, y, 0, w.revertDoc) + c.Cols(16, 2)
		c.Text(c.Ellipsize("Not saved: "+w.saveErr, r.X+r.W-pad-bx, 13, false), bx, y+c.Rows(6, 0), 13, false, th.Error)
		y += c.RowHeight() + c.Rows(16, 0)
	}
	return ui.Rect{X: x, Y: y, W: width, H: r.Y + r.H - y - pad}, true
}

// dashed outlines r.
func dashed(c *ui.Canvas, r ui.Rect, col ui.RGBA) {
	t, dash := c.Cols(1, 1), c.Cols(6, 1)
	if t > 2 {
		t = 1 // cell backends count in characters
	}
	for x := r.X; x < r.X+r.W; x += 2 * dash {
		n := min(dash, r.X+r.W-x)
		c.Fill(ui.Rect{X: x, Y: r.Y, W: n, H: t}, col)
		c.Fill(ui.Rect{X: x, Y: r.Y + r.H - t, W: n, H: t}, col)
	}
	for y := r.Y; y < r.Y+r.H; y += 2 * dash {
		n := min(dash, r.Y+r.H-y)
		c.Fill(ui.Rect{X: r.X, Y: y, W: t, H: n}, col)
		c.Fill(ui.Rect{X: r.X + r.W - t, Y: y, W: t, H: n}, col)
	}
}

// addRow draws the placeholder that ends a list: a dashed box with a plus.
// click gets the box's lower left corner, where a menu can open.
func addRow(c *ui.Canvas, r ui.Rect, name string, click func(x, y int32)) {
	th := c.Theme()
	col := th.Faint
	if c.Hovered(r) {
		col = th.Accent
	}
	dashed(c, r, col)
	c.Text("+", r.X+(r.W-c.TextWidth("+", 18, false))/2, r.Y+(r.H-c.LineHeight(18, false))/2, 18, false, col)
	c.Region(r, name)
	c.HandCursor(r)
	c.Tooltip(r, name)
	c.OnClick(r, func(bool) { click(r.X, r.Y+r.H) })
}

// listWithAdd draws l with its add row right under the last item, and returns
// the y below that row.
func listWithAdd(c *ui.Canvas, l *ui.List, r ui.Rect, name string, click func(x, y int32)) int32 {
	gap, add := c.Rows(8, 0), c.RowHeight()+c.Rows(8, 0)
	var h int32
	if n := int32(len(l.Items)); n > 0 {
		h = max(c.RowHeight(), min(n*c.RowHeight()+2, r.H-add-gap))
		l.Draw(c, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: h})
		h += gap
	}
	addRow(c, ui.Rect{X: r.X, Y: r.Y + h, W: r.W, H: add}, name, click)
	return r.Y + h + add
}

func (w *window) drawTiers(c *ui.Canvas, r ui.Rect) {
	r, ok := w.editorHeader(c, r)
	if !ok {
		return
	}
	e, th := &w.ed, c.Theme()
	rh := c.RowHeight() + c.Rows(10, 0)
	gap := c.Cols(24, 2)
	lw := (r.W - gap) / 2
	e.tiers.Items = e.tiers.Items[:0]
	for i, t := range w.doc.P.Tiers {
		s := fmt.Sprintf("%d. %s", i+1, t.Name)
		if len(t.Backends) == 0 {
			s += "  (empty)"
		}
		e.tiers.Items = append(e.tiers.Items, s)
	}
	e.tiers.Selected = max(0, min(e.tiers.Selected, len(e.tiers.Items)-1))
	ly := listWithAdd(c, &e.tiers, ui.Rect{X: r.X, Y: r.Y, W: lw, H: r.H / 2}, "Add tier", func(x, y int32) {
		if !w.doc.canAddClaude() {
			w.addTier()
			return
		}
		c.OpenMenuItems(x, y, []ui.MenuItem{
			{Label: "Claude (Haiku, Sonnet)", Do: func() {
				w.doc.addClaude()
				w.ed.tiers.Selected = len(w.doc.P.Tiers) - 1
				w.commit()
			}},
			{Label: "New tier...", Do: w.addTier},
		})
	})
	ly += c.Rows(20, 1)
	c.Text("Unassigned", r.X, ly, 13, true, th.Muted)
	ly += rh
	e.spareName = w.doc.unassigned()
	e.spare.Items = e.spare.Items[:0]
	for _, name := range e.spareName {
		e.spare.Items = append(e.spare.Items, w.describe(name))
	}
	listWithAdd(c, &e.spare, ui.Rect{X: r.X, Y: ly, W: lw, H: r.Y + r.H - ly}, "New endpoint", func(int32, int32) { w.editEndpoint(-1, "") })

	e.dropZone = ui.Rect{}
	t := w.selTier()
	if t < 0 {
		return
	}

	// Right half: the tier's options, then its endpoints.
	tier := w.doc.P.Tiers[t]
	x := r.X + lw + gap
	width := r.X + r.W - x
	y := r.Y
	c.Text(tier.Name, x, y, 18, true, th.Text)
	y += rh + c.Rows(4, 0)
	e.required.On = tier.Required // Set would call OnChange
	sw := e.required.Draw(c, x, y)
	c.Tooltip(ui.Rect{X: x, Y: y, W: sw, H: c.RowHeight()}, "Claude must try this tier before starting a subagent")
	y += rh
	label := c.Cols(100, 11)
	c.Text("Algorithm", x, y+c.Rows(6, 0), 13, false, th.Muted)
	c.Tooltip(ui.Rect{X: x, Y: y, W: label, H: c.RowHeight()}, "How an endpoint is picked")
	spreadY := y
	y += rh + c.Rows(8, 0)
	c.Fill(ui.Rect{X: x, Y: y, W: width, H: max(1, c.Rows(1, 0))}, th.Line)
	y += c.Rows(12, 1)

	e.members.Items = e.members.Items[:0]
	for _, name := range tier.Backends {
		e.members.Items = append(e.members.Items, w.describe(name))
	}
	e.dropZone = ui.Rect{X: x, Y: y, W: width, H: r.Y + r.H - y}
	if n := int32(len(tier.Backends)); n > 0 {
		e.members.Draw(c, ui.Rect{X: x, Y: y, W: width, H: min(n*c.RowHeight()+2, e.dropZone.H)})
	} else {
		box := ui.Rect{X: x, Y: y, W: width, H: c.RowHeight() + c.Rows(8, 0)}
		dashed(c, box, th.Faint)
		c.Tooltip(box, "Drag an endpoint here")
	}
	if e.dragOver {
		dashed(c, e.dropZone, th.Accent)
	}
	// Last, so its open list is on top of the endpoints.
	e.spread.Selected = max(0, slices.Index(spreads, tier.Spread))
	e.spread.Draw(c, x+label, spreadY, min(c.Cols(200, 20), width-label))
}

// describe is an endpoint's row text.
func (w *window) describe(name string) string {
	k := w.doc.backendIndex(name)
	if k < 0 {
		return name
	}
	b := w.doc.P.Backends[k]
	return fmt.Sprintf("%s  (%s %s)", name, b.Class, b.Model)
}

// moveTo puts an endpoint in the tier named tier.
func (w *window) moveTo(tier, endpoint string) {
	if j := w.doc.tierIndex(tier); j >= 0 {
		w.doc.assign(j, endpoint)
		w.ed.members.Selected, w.ed.spare.Selected = -1, -1
		w.commit()
	}
}

// askName prompts for a name; apply's error keeps the dialog open.
func (w *window) askName(title, value string, apply func(string) error) {
	f := &ui.Field{Text: value, Placeholder: "Name"}
	body := &formBody{rows: []formRow{{label: "Name", field: f}}}
	d := &ui.Dialog{Title: title, Body: body, BodySize: ui.Size{W: 460, H: 100}}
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
	w.askName("Add tier", "", func(name string) error {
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
	w.askName("Rename tier "+old, old, func(name string) error {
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

func (w *window) renameEndpoint(i int) {
	old := w.doc.P.Backends[i].Name
	w.askName("Rename endpoint "+old, old, func(name string) error {
		j := w.doc.backendIndex(old)
		if j < 0 {
			return nil
		}
		b := w.doc.P.Backends[j]
		b.Name = name
		if err := w.doc.putBackend(j, b); err != nil {
			return err
		}
		w.commit()
		return nil
	})
}

func (w *window) removeTier(i int) {
	name := w.doc.P.Tiers[i].Name
	w.app.ConfirmDanger("Remove tier", "Remove tier \""+name+"\"?", "Remove", func() {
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
		}
	})
}

type formRow struct {
	label string
	field *ui.Field
	combo *ui.Combo
	hint  string      // shown on hover over the label
	show  func() bool // nil: always
}

type check struct {
	label, hint string
	on          *bool
}

// formBody is a dialog body of labelled inputs and checkboxes.
type formBody struct {
	rows   []formRow
	checks []check
	err    string
}

func (f *formBody) Draw(c *ui.Canvas, r ui.Rect) {
	th := c.Theme()
	rh := c.RowHeight() + c.Rows(10, 0)
	lw := c.Cols(100, 12)
	y := r.Y
	type placed struct {
		combo *ui.Combo
		y     int32
	}
	var combos []placed
	for _, row := range f.rows {
		if row.show != nil && !row.show() {
			continue
		}
		c.Text(row.label, r.X, y+c.Rows(6, 0), 13, false, th.Muted)
		if row.hint != "" {
			c.Tooltip(ui.Rect{X: r.X, Y: y, W: lw, H: c.RowHeight()}, row.hint)
		}
		if row.field != nil {
			row.field.Draw(c, r.X+lw, y, r.W-lw)
		}
		if row.combo != nil {
			combos = append(combos, placed{row.combo, y})
		}
		y += rh
	}
	x := r.X
	for _, ck := range f.checks {
		w := c.Checkbox(x, y+c.Rows(4, 0), *ck.on, ck.label, func() { *ck.on = !*ck.on })
		c.Tooltip(ui.Rect{X: x, Y: y, W: w, H: rh}, ck.hint)
		x += w + c.Cols(14, 2)
	}
	if len(f.checks) > 0 {
		y += rh
	}
	if f.err != "" {
		text(c, f.err, r.X, y+c.Rows(4, 0), r.W, th.Error)
	}
	// Combos draw last so their lists open on top.
	for _, p := range combos {
		p.combo.Draw(c, r.X+lw, p.y, r.W-lw)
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

// classFields lists the endpoint fields each type uses.
var classFields = map[string][]string{
	"claude":     {"model"},
	"cloudflare": {"model", "credential", "account"},
	"kaggle":     {"model"},
	"llamacpp":   {"url", "model", "credential"},
	"ollama":     {"url", "model"},
	"openai":     {"url", "model", "credential"},
}

// editEndpoint adds (i < 0) or edits an endpoint. A new one is assigned to
// the tier named into, if any.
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
	name := field(b.Name, "")
	url := field(b.URL, "https://...")
	model := field(b.Model, "")
	cred := field(b.Credential, "store:NAME")
	account := field(b.Account, "store:NAME")
	public := b.PublicOnly
	// used reports whether the chosen type has this field; a value the
	// endpoint already had stays visible while its type is unchanged.
	used := func(key, had string) func() bool {
		return func() bool {
			cl := classes[class.Selected]
			return slices.Contains(classFields[cl], key) || had != "" && cl == b.Class
		}
	}
	const ref = "store:NAME, env:NAME or cmd:COMMAND, never the key itself"
	rows := []formRow{
		{label: "Name", field: name}, {label: "Type", combo: class},
		{label: "URL", field: url, show: used("url", b.URL)},
		{label: "Model", field: model, show: used("model", b.Model)},
		{label: "API key", field: cred, hint: ref, show: used("credential", b.Credential)},
		{label: "Account", field: account, hint: ref, show: used("account", b.Account)},
	}
	body := &formBody{rows: rows, checks: []check{{"Public only", "Check if this endpoint must not see private code", &public}}}
	d := &ui.Dialog{Title: title, Body: body, BodySize: ui.Size{W: 560, H: 300}}
	d.Right = []ui.DialogButton{
		{Label: "Cancel", Cancel: true},
		{Label: "OK", Default: true, Keep: true, Do: func() {
			value := func(row int) string {
				if rows[row].show() {
					return strings.TrimSpace(rows[row].field.Text)
				}
				return ""
			}
			nb := policy.Backend{
				Name: name.Text, Class: classes[class.Selected], URL: value(2), Model: value(3),
				Credential: value(4), Account: value(5), PublicOnly: public,
			}
			if err := w.doc.putBackend(w.doc.backendIndex(old), nb); err != nil {
				body.err = err.Error()
				return
			}
			if t := w.doc.tierIndex(into); t >= 0 {
				w.doc.assign(t, strings.TrimSpace(nb.Name))
			}
			w.commit()
			w.app.Post(d.Close)
		}},
	}
	d.Open(w.app)
}

// editorEvent routes input on the Delegation Ladder page.
func (w *window) editorEvent(e ui.Event) bool {
	if w.doc == nil {
		return false
	}
	ed := &w.ed
	if ed.spread.Event(e) || ed.required.Event(e) {
		return true
	}
	// Every list sees every event: a click in one takes the keyboard from the others.
	tiers := ed.tiers.Event(e)
	members := ed.members.Event(e)
	if e.Kind == ui.EventMouseDown {
		ed.spare.Selected = -1 // so that dragSpare sees which row was pressed
	}
	spare := ed.spare.Event(e)
	w.dragSpare(e, spare)
	return tiers || members || spare
}

// dragSpare drops a row dragged out of the unassigned list onto the selected
// tier's endpoints. used says the list took the event.
func (w *window) dragSpare(e ui.Event, used bool) {
	ed := &w.ed
	over := func() bool {
		z := ed.dropZone
		return e.X >= z.X && e.X < z.X+z.W && e.Y >= z.Y && e.Y < z.Y+z.H
	}
	switch e.Kind {
	case ui.EventMouseDown:
		ed.drag, ed.dragOver = "", false
		// A press on a row selects it; a press on its buttons does not.
		if i := ed.spare.Selected; used && e.Button == 1 && i >= 0 && i < len(ed.spareName) {
			ed.drag = ed.spareName[i]
		}
	case ui.EventMouseMove:
		if on := ed.drag != "" && over(); on != ed.dragOver {
			ed.dragOver = on
			w.app.Invalidate()
		}
	case ui.EventMouseUp:
		name := ed.drag
		ed.drag, ed.dragOver = "", false
		if t := w.selTier(); name != "" && t >= 0 && over() {
			w.moveTo(w.doc.P.Tiers[t].Name, name)
		}
	}
}
