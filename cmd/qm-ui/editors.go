package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/policy"
)

var spreads = []string{"ordered", "least-used-today", "least-busy"}

// editors is the widget state of the Delegation Ladder page.
type editors struct {
	tiers    ui.List
	members  ui.List // the selected tier's endpoints
	required ui.Switch
	spread   ui.Combo

	// "+" appends a blank row that is named in place.
	addingTier, addingSpare bool
	nameErr                 string // why the typed name was refused

	spare     ui.List // endpoints in no tier
	spareName []string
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
	for _, l := range []*ui.List{&e.tiers, &e.members, &e.spare} {
		l.Borderless = true
		l.OnCancel = func(int) { e.nameErr = "" }
	}
	// tier reports whether row i is a tier, not the one being added.
	tier := func(i int) bool { return w.doc != nil && i >= 0 && i < len(w.doc.P.Tiers) }
	renameTier := func(i int) {
		if tier(i) {
			e.tiers.Edit(i, w.doc.P.Tiers[i].Name)
		}
	}
	e.tiers.OnActivate = renameTier
	e.tiers.OnEdit = renameTier
	e.tiers.OnRemove = func(i int) {
		if tier(i) {
			w.removeTier(i)
		}
	}
	e.tiers.OnMove = func(from, to int) {
		if tier(from) && tier(to) {
			w.doc.moveTier(from, to)
			w.commit()
		}
	}
	e.tiers.AddLabel = "Add tier"
	e.tiers.AddOutline = ui.OutlineDashed
	e.tiers.OnAdd = func() {
		e.addingTier = true
		addBlank(&e.tiers)
	}
	e.tiers.OnRename = func(i int, name string) bool {
		return w.named(name, func(name string) error {
			switch {
			case tier(i):
				if name == w.doc.P.Tiers[i].Name {
					return nil
				}
				if err := w.doc.renameTier(i, name); err != nil {
					return err
				}
			default:
				if err := w.doc.addTier(name); err != nil {
					return err
				}
			}
			w.commit()
			return nil
		})
	}
	e.spare.AddLabel = "New endpoint"
	e.members.Widths, e.spare.Widths = endpointWidths, endpointWidths
	e.members.Cells = func(i int) []ui.ListCell { return w.endpointCells(e.members.Items[i]) }
	e.spare.Cells = func(i int) []ui.ListCell { return w.endpointCells(e.spare.Items[i]) }
	e.spare.AddOutline = ui.OutlineDashed
	e.spare.OnAdd = func() {
		e.addingSpare = true
		addBlank(&e.spare)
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
				l.list.Edit(i, w.doc.P.Backends[k].Name)
			}
		}
		l.list.OnRename = func(i int, name string) bool {
			k := l.endpoint(i)
			return w.named(name, func(name string) error {
				if k < 0 {
					return w.newEndpoint(name)
				}
				b := w.doc.P.Backends[k]
				if name == b.Name {
					return nil
				}
				b.Name = name
				if err := w.doc.putBackend(k, b); err != nil {
					return err
				}
				w.commit()
				return nil
			})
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
	// Endpoints are dragged between the two lists; the X and the menu make the
	// same moves.
	e.members.DragTo = []*ui.List{&e.spare}
	e.spare.DragTo = []*ui.List{&e.members}
	e.members.OnReceive = func(_ *ui.List, i, to int) {
		if t := w.selTier(); t >= 0 && i < len(e.spareName) {
			w.doc.assign(t, e.spareName[i])
			w.doc.moveBackend(t, len(w.doc.P.Tiers[t].Backends)-1, to)
			w.commit()
		}
	}
	e.spare.OnReceive = func(_ *ui.List, i, _ int) {
		if t := w.selTier(); t >= 0 && i < len(w.doc.P.Tiers[t].Backends) {
			w.doc.unassign(t, w.doc.P.Tiers[t].Backends[i])
			w.commit()
		}
	}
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
	e.spread.Items = []string{"Linear", "Least used", "Least busy"}
	e.spread.Hints = []string{"First free, in list order", "The one used least today", "The one running the fewest jobs"}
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

// addBlank appends a row to l and opens it for typing.
func addBlank(l *ui.List) {
	l.Items = append(l.Items, "")
	l.Edit(len(l.Items)-1, "")
}

// named applies a name typed into a row; an empty one changes nothing. It
// reports false, keeping the field open, if the name was refused.
func (w *window) named(name string, apply func(string) error) bool {
	w.ed.nameErr = ""
	if name = strings.TrimSpace(name); name == "" || w.doc == nil {
		return true
	}
	if err := apply(name); err != nil {
		w.ed.nameErr = err.Error()
		return false
	}
	return true
}

// newEndpoint asks for the rest of a new endpoint, which needs at least a type.
func (w *window) newEndpoint(name string) error {
	if w.doc.backendIndex(name) >= 0 {
		return fmt.Errorf("endpoint %q already exists", name)
	}
	// Posted: the list is still closing its field.
	w.app.Post(func() { w.editEndpoint(-1, name) })
	return nil
}

// listHeight is what a list with an add row takes, up to limit.
func listHeight(c *ui.Canvas, l *ui.List, limit int32) int32 {
	return max(c.RowHeight(), min(int32(len(l.Items)+1)*c.RowHeight(), limit))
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
	e.addingTier = e.addingTier && e.tiers.Editing() >= 0
	e.addingSpare = e.addingSpare && e.spare.Editing() >= 0
	if e.tiers.Editing() < 0 && e.members.Editing() < 0 && e.spare.Editing() < 0 {
		e.nameErr = ""
	}
	e.tiers.Items = e.tiers.Items[:0]
	for i, t := range w.doc.P.Tiers {
		s := fmt.Sprintf("%d. %s", i+1, t.Name)
		if len(t.Backends) == 0 {
			s += "  (empty)"
		}
		e.tiers.Items = append(e.tiers.Items, s)
	}
	if e.addingTier {
		e.tiers.Items = append(e.tiers.Items, "")
	}
	e.tiers.Selected = max(0, min(e.tiers.Selected, len(e.tiers.Items)-1))
	top := listHeight(c, &e.tiers, r.H/2)
	e.tiers.Draw(c, ui.Rect{X: r.X, Y: r.Y, W: lw, H: top})
	ly := r.Y + top
	if w.doc.canAddClaude() {
		ly += c.Rows(8, 1)
		c.Button("Add Claude tier", r.X, ly, 0, func() {
			w.doc.addClaude()
			e.tiers.Selected = len(w.doc.P.Tiers) - 1
			w.commit()
		})
		ly += c.RowHeight()
	}
	ly += c.Rows(20, 1)
	c.Text("Unassigned", r.X, ly, 13, true, th.Muted)
	ly += c.LineHeight(13, true) + c.Rows(8, 1)
	e.spareName = w.doc.unassigned()
	e.spare.Items = e.spare.Items[:0]
	for _, name := range e.spareName {
		e.spare.Items = append(e.spare.Items, name)
	}
	if e.addingSpare {
		e.spare.Items = append(e.spare.Items, "")
	}
	e.spare.Draw(c, ui.Rect{X: r.X, Y: ly, W: lw, H: r.Y + r.H - ly})
	if e.nameErr != "" {
		c.Text(c.Ellipsize(e.nameErr, lw, 13, false), r.X, r.Y+r.H-c.LineHeight(13, false), 13, false, th.Error)
	}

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
		e.members.Items = append(e.members.Items, name)
	}
	// The list takes the whole column, so a drop below its rows lands too.
	e.members.Draw(c, ui.Rect{X: x, Y: y, W: width, H: r.Y + r.H - y})
	if len(tier.Backends) == 0 {
		box := ui.Rect{X: x, Y: y, W: width, H: c.Rows(40, 1)}
		dashed(c, box, th.Faint)
		c.Tooltip(box, "Drag an endpoint here")
	}
	// Last, so its open list is on top of the endpoints.
	e.spread.Selected = max(0, slices.Index(spreads, tier.Spread))
	e.spread.Draw(c, x+label, spreadY, min(c.Cols(200, 20), width-label))
}

// endpointWidths are the columns of an endpoint row: name, type, model. Both
// endpoint lists use them, so their columns line up.
var endpointWidths = []float64{160, 120, 0}

// endpointCells are the chips after an endpoint's name.
func (w *window) endpointCells(name string) []ui.ListCell {
	k := w.doc.backendIndex(name)
	if k < 0 {
		return nil
	}
	b := w.doc.P.Backends[k]
	var cells []ui.ListCell
	model := b.Model
	if b.Class == "claude" {
		model = claudeLabel(model)
	}
	for _, t := range []string{b.Class, model} {
		cells = append(cells, ui.ListCell{Text: t, Chip: t != ""})
	}
	return cells
}

// moveTo puts an endpoint in the tier named tier.
func (w *window) moveTo(tier, endpoint string) {
	if j := w.doc.tierIndex(tier); j >= 0 {
		w.doc.assign(j, endpoint)
		w.ed.members.Selected, w.ed.spare.Selected = -1, -1
		w.commit()
	}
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
	// Every shown list sees every event: a click in one ends the edit in the others.
	used := false
	for _, row := range f.rows {
		if row.combo != nil && (row.show == nil || row.show()) {
			used = row.combo.Event(e) || used
		}
	}
	return used
}

// The Claude model list offers the family aliases, then the pinned versions that are neither deprecated nor limited access. Any
// other name can be typed.
var claudeAliases = []string{"haiku", "sonnet", "opus", "fable"}

var claudeVersions = []string{
	"claude-haiku-5-5", "claude-haiku-4-5-20251001",
	"claude-sonnet-5-6", "claude-sonnet-5-5", "claude-sonnet-5", "claude-sonnet-4-6",
	"claude-opus-5-6", "claude-opus-5-5", "claude-opus-5", "claude-opus-4-8", "claude-opus-4-7", "claude-opus-4-6",
	"claude-fable-5-2", "claude-fable-5-1", "claude-fable-5",
}

// latest marks an alias, which follows the newest version of its family.
const latest = " · latest"

// claudeLabel is how a Claude model name reads.
func claudeLabel(model string) string {
	if slices.Contains(claudeAliases, model) {
		return model + latest
	}
	return model
}

func claudeCombo(model string) *ui.Combo {
	var items []string
	for _, m := range append(slices.Clone(claudeAliases), claudeVersions...) {
		items = append(items, claudeLabel(m))
	}
	cb := &ui.Combo{Items: items, Mode: ui.ComboEdit, Groups: map[int]string{len(claudeAliases): ""}}
	cb.SetText(claudeLabel(model))
	return cb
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

// editEndpoint edits an endpoint, or adds one (i < 0) named newName.
func (w *window) editEndpoint(i int, newName string) {
	if w.doc == nil {
		return
	}
	b := policy.Backend{Name: newName}
	title, old := "New endpoint", ""
	if i >= 0 {
		b = w.doc.P.Backends[i]
		title, old = "Endpoint "+b.Name, b.Name
	}
	classes := policy.Classes()
	// A kaggle endpoint cannot answer a request, so it is not offered; one
	// already in the file keeps its type.
	classes = slices.DeleteFunc(classes, func(c string) bool { return c == "kaggle" && b.Class != c })
	slices.Sort(classes)
	class := &ui.Combo{Items: classes, Selected: max(0, slices.Index(classes, b.Class))}
	field := func(v, hint string) *ui.Field { return &ui.Field{Text: v, Placeholder: hint} }
	name := field(b.Name, "")
	url := field(b.URL, "https://...")
	model := field(b.Model, "")
	claude := claudeCombo("")
	if b.Class == "claude" {
		claude = claudeCombo(b.Model)
	}
	isClaude := func() bool { return classes[class.Selected] == "claude" }
	cred := field(b.Credential, "store:NAME")
	account := field(b.Account, "store:NAME")
	jobs := field("", "1")
	if b.MaxJobs > 0 {
		jobs.Text = strconv.Itoa(b.MaxJobs)
	}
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
		{label: "Model", combo: claude, show: isClaude},
		{label: "URL", field: url, show: used("url", b.URL)},
		{label: "Model", field: model, show: func() bool { return !isClaude() && used("model", b.Model)() }},
		{label: "API key", field: cred, hint: ref, show: used("credential", b.Credential)},
		{label: "Account", field: account, hint: ref, show: used("account", b.Account)},
		{label: "Jobs", field: jobs, hint: "How many this endpoint runs at once", show: func() bool { return !isClaude() }},
	}
	body := &formBody{rows: rows, checks: []check{{"Public only", "Check if this endpoint must not see private code", &public}}}
	d := &ui.Dialog{Title: title, Body: body, BodySize: ui.Size{W: 560, H: 340}}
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
				Name: name.Text, Class: classes[class.Selected], URL: value(3), Model: value(4),
				Credential: value(5), Account: value(6), PublicOnly: public,
			}
			if isClaude() {
				nb.Model = strings.TrimSuffix(strings.TrimSpace(claude.Text()), latest)
			}
			if v := value(7); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 {
					body.err = "Jobs must be a whole number, 1 or more"
					return
				}
				nb.MaxJobs = n
			}
			if err := w.doc.putBackend(w.doc.backendIndex(old), nb); err != nil {
				body.err = err.Error()
				return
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
	spare := ed.spare.Event(e)
	return tiers || members || spare
}
