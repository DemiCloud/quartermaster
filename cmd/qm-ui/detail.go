package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/target"
)

// kindHelp says what each kind of item is.
var kindHelp = map[string]string{
	inventory.Plugin: "A plugin is an add-on package that can bring skills, agents, hooks and MCP servers.",
	inventory.Skill:  "A skill is a set of instructions Claude loads when a task matches its description.",
	inventory.Agent:  "An agent is a subagent definition: a prompt, tools and a model Claude can delegate to.",
	inventory.MCP:    "An MCP server gives Claude extra tools.",
	inventory.Hook:   "A hook is a command Claude Code runs automatically at a given moment.",
	inventory.File:   "A config or instruction file Claude Code reads.",
}

// noteBody is a dialog body: wrapped text, then an optional text box that
// fills the rest. save, when set, runs on Ctrl+S.
type noteBody struct {
	lines []string
	ta    *ui.TextArea
	save  func()
	// code, when set, owns ta and is recoloured after edits.
	code    *ui.CodeBlock
	colored string
}

func (b *noteBody) Draw(c *ui.Canvas, r ui.Rect) {
	lh := c.LineHeight(13, false) + c.Rows(2, 0)
	y := r.Y
	for i, p := range b.lines {
		col := c.Theme().Text
		if i > 0 {
			col = c.Theme().Muted
		}
		for _, l := range c.Wrap(p, r.W, 13) {
			c.Text(l, r.X, y, 13, false, col)
			y += lh
		}
		y += c.Rows(4, 0)
	}
	if b.code != nil {
		// The library colours on Set only, not as the user types.
		if now := b.ta.Text(); now != b.colored {
			b.code.SetLang(b.code.Lang())
			b.colored = now
		}
	}
	if b.ta != nil {
		b.ta.Draw(c, ui.Rect{X: r.X, Y: y, W: r.W, H: r.Y + r.H - y})
	}
}

func (b *noteBody) Event(e ui.Event) bool {
	if b.save != nil && e.Kind == ui.EventKey && e.Ctrl && e.Key == ui.KeyS {
		b.save()
		return true
	}
	return false
}

// expandTabs is how a TextArea shows a line.
func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// restoreText undoes a TextArea's tab and CRLF conversion: lines that were not
// touched come back byte for byte, new lines follow the file's indent style.
func restoreText(orig, edited string) string {
	eol := "\n"
	if strings.Contains(orig, "\r\n") {
		eol = "\r\n"
	}
	was := map[string][]string{}
	tabs := false
	for _, l := range strings.Split(orig, "\n") {
		l = strings.TrimSuffix(l, "\r")
		k := expandTabs(l)
		was[k] = append(was[k], l)
		tabs = tabs || strings.HasPrefix(l, "\t")
	}
	lines := strings.Split(strings.ReplaceAll(edited, "\r\n", "\n"), "\n")
	for i, l := range lines {
		if q := was[l]; len(q) > 0 {
			lines[i] = q[0]
			if len(q) > 1 {
				was[l] = q[1:]
			}
			continue
		}
		if tabs {
			rest := strings.TrimLeft(l, " ")
			n := len(l) - len(rest)
			lines[i] = strings.Repeat("\t", n/4) + strings.Repeat(" ", n%4) + rest
		}
	}
	return strings.Join(lines, eol)
}

// saveFile writes an edited config file, keeping a backup in stateDir.
func saveFile(path string, orig, data []byte, stateDir string, now time.Time) error {
	if strings.EqualFold(filepath.Ext(path), ".json") && !json.Valid(data) {
		return errors.New("not saved: this is no longer valid JSON")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	return writeChecked(real, orig, data, stateDir, now)
}

func (w *window) toggleButton(it inventory.Item, d *ui.Dialog) []ui.DialogButton {
	if !canToggle(it.Kind) || w.tgt.Kind != target.Local {
		return nil
	}
	label := strings.TrimPrefix(toggleLabel(it), "&")
	return []ui.DialogButton{{Label: label, Keep: true, Do: func() {
		d.Close()
		w.toggle(it)
	}}}
}

// open shows the item behind a row: what it is, its code, and what can be done.
func (w *window) open(tab, row int) {
	it, ok := w.item(tab, row)
	if !ok {
		return
	}
	switch {
	case it.Kind == inventory.Hook:
		w.openHook(it)
	case fileBacked(it):
		w.openFile(it.Name, it.Path, kindHelp[it.Kind], &it)
	default:
		d := &ui.Dialog{Title: it.Name, BodySize: ui.Size{W: 700, H: 300}}
		ta := ui.NewTextArea(detailText(it))
		ta.ReadOnly = true
		d.Body = &noteBody{lines: []string{kindHelp[it.Kind]}, ta: ta}
		d.Left = w.toggleButton(it, d)
		if it.Path != "" && w.tgt.Kind == target.Local {
			d.Left = append(d.Left, ui.DialogButton{Label: "Open config file", Keep: true, Do: func() {
				d.Close()
				w.openFile(filepath.Base(it.Path), it.Path, "The file this is configured in.", nil)
			}})
		}
		d.Right = []ui.DialogButton{{Label: "Close", Default: true, Cancel: true}}
		d.Open(w.app)
	}
}

func (w *window) openHook(it inventory.Item) {
	h := w.hookInfo[hookKey(it)]
	d := &ui.Dialog{Title: "Hook: " + h.Name, BodySize: ui.Size{W: 760, H: 380}}
	ta := ui.NewTextArea(fmt.Sprintf("Event:    %s\nMatcher:  %s\nCommand:  %s\nSettings: %s\n",
		it.Name, dash(h.Matcher), h.Command, it.Source))
	ta.ReadOnly = true
	state := "Enabled: Claude Code runs it."
	if !it.Enabled {
		state = "Disabled: qm removed it from settings.json and keeps it to put back."
	}
	d.Body = &noteBody{lines: []string{h.When + ". " + h.Does + ".", h.Long, state}, ta: ta}
	d.Left = w.toggleButton(it, d)
	if w.tgt.Kind == target.Local {
		d.Left = append(d.Left, ui.DialogButton{Label: "Edit settings.json", Keep: true, Do: func() {
			d.Close()
			w.openFile("settings.json", filepath.Join(w.tgt.Claude, "settings.json"), "Claude Code settings; hooks are under \"hooks\".", nil)
		}})
	}
	d.Right = []ui.DialogButton{{Label: "Close", Default: true, Cancel: true}}
	d.Open(w.app)
}

// openFile shows a file in an editor. On the Local target it can be saved.
// it, when set, is the item the file defines.
func (w *window) openFile(title, path, help string, it *inventory.Item) {
	text, err := inventory.ReadFile(w.tgt.Claude, path)
	if err != nil {
		w.app.Alert("Cannot open "+title, err.Error())
		return
	}
	orig := []byte(text)
	code := ui.NewCodeBlock(text, ui.LangForFile(path))
	ta := &code.TextArea
	base := ta.Text()
	editable := w.tgt.Kind == target.Local
	ta.ReadOnly = !editable
	d := &ui.Dialog{Title: title, BodySize: ui.Size{W: 900, H: 500}}
	body := &noteBody{ta: ta, code: code, colored: base}
	note := "Read-only: only files on the Local target can be edited."
	if editable {
		note = "Edit below, then Save (Ctrl+S). The old version is backed up first."
	}
	body.lines = []string{help, path + "  -  " + note}
	save := func() {
		if ta.Text() == base {
			w.app.Toast("No changes")
			return
		}
		data := []byte(restoreText(string(orig), ta.Text()))
		if err := saveFile(path, orig, data, w.tgt.State, time.Now()); err != nil {
			w.app.Alert("Cannot save "+title, err.Error())
			return
		}
		orig, base = data, ta.Text()
		w.reload()
		w.app.Toast("Saved " + title)
	}
	if editable {
		body.save = save
		d.Right = append(d.Right, ui.DialogButton{Label: "Save", Keep: true, Do: save})
	}
	d.Right = append(d.Right, ui.DialogButton{Label: "Close", Cancel: true, Keep: true, Do: func() {
		if ta.Text() == base {
			w.app.Post(d.Close)
			return
		}
		w.app.ConfirmDanger("Discard changes?", "Your edits to "+title+" have not been saved.", "Discard", func() { w.app.Post(d.Close) })
	}})
	d.Left = []ui.DialogButton{{Label: "Copy all", Keep: true, Do: func() {
		w.app.SetClipboard(ta.Text())
		w.app.Toast("Copied")
	}}}
	if it != nil {
		d.Left = append(d.Left, w.toggleButton(*it, d)...)
	}
	d.Body = body
	d.Open(w.app)
	if editable {
		w.app.Focus(ta)
	}
}

// openRecord shows one row of a log table with its column names.
func (w *window) openRecord(tab, row int) {
	t := &w.tables[tab]
	var b strings.Builder
	for i, col := range t.Columns {
		fmt.Fprintf(&b, "%-12s %s\n", col.Title+":", t.Cell(row, i))
	}
	ta := ui.NewTextArea(b.String())
	ta.ReadOnly, ta.NoLineNumbers = true, true
	title := tableTitle(tab)
	d := &ui.Dialog{Title: title, BodySize: ui.Size{W: 640, H: 340}, Body: &noteBody{lines: []string{tableHelp(tab)}, ta: ta},
		Right: []ui.DialogButton{{Label: "Close", Default: true, Cancel: true}}}
	d.Open(w.app)
}

// fileExists reports whether path is there.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
