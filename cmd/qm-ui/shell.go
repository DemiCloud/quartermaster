package main

import (
	"path/filepath"
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/target"
	"github.com/demicloud/quartermaster/internal/version"
)

// menus is the menu bar that doubles as the title row.
func (w *window) menus() []ui.Menu {
	return []ui.Menu{
		{Label: "&File", Items: []ui.MenuItem{
			{Label: "&Refresh", Shortcut: "F5", Do: w.reload},
			{Label: "&Target", Sub: w.targetMenu()},
			{Label: "&Install qm hooks...", Disabled: w.tgt.Kind != target.Local, Do: func() { w.confirmHooks("install") }},
			{Label: "&Uninstall qm hooks...", Disabled: w.tgt.Kind != target.Local, Do: func() { w.confirmHooks("uninstall") }},
			{Separator: true},
			{Label: "&Quit", Do: w.quit},
		}},
		{Label: "&Edit", Items: w.editMenu()},
		{Label: "&View", Items: w.viewMenu()},
		{Label: "&Help", Items: []ui.MenuItem{
			{Label: "&About Quartermaster", Do: func() {
				w.app.About(ui.AboutInfo{Name: "Quartermaster", Version: version.Print(), Description: "Window onto qm's inventory and delegation log"})
			}},
		}},
	}
}

// quit closes the window, asking first if the ladder has unsaved edits.
func (w *window) quit() {
	if w.doc == nil || !w.doc.Dirty {
		w.app.Quit()
		return
	}
	w.app.ConfirmDanger("Quit?", "The ladder has unsaved changes.", "Discard and quit", w.app.Quit)
}

// table is the selected tab's table, or nil on a page.
func (w *window) table() *ui.Table {
	if i := w.tableIdx(); i >= 0 {
		return &w.tables[i]
	}
	return nil
}

// editMenu offers what can be done to the selected row.
func (w *window) editMenu() []ui.MenuItem {
	t := w.table()
	if t == nil {
		return []ui.MenuItem{{Label: "Nothing to edit", Disabled: true}}
	}
	row := t.Cursor()
	if len(t.Selected()) == 0 {
		row = -1
	}
	return w.rowMenu(w.tableIdx(), row)
}

// rowMenu is the menu for a row of tab i (-1 for none): open, enable/disable
// (Local target only), then the copy items. It serves both the Edit menu and right-click.
func (w *window) rowMenu(i, row int) []ui.MenuItem {
	var items []ui.MenuItem
	if it, ok := w.item(i, row); ok {
		items = append(items, ui.MenuItem{Label: "&Open", Shortcut: "Enter", Do: func() { w.open(i, row) }})
		if canToggle(it.Kind) {
			items = append(items, ui.MenuItem{Label: toggleLabel(it), Shortcut: "Ctrl+E", Disabled: w.tgt.Kind != target.Local, Do: func() { w.toggle(it) }})
		}
		items = append(items, ui.MenuItem{Separator: true})
	}
	t := &w.tables[i]
	return append(items,
		ui.MenuItem{Label: "Copy &row", Disabled: row < 0, Do: func() { w.copyRows(t, true) }},
		ui.MenuItem{Label: "Copy &all shown", Do: func() { w.copyRows(t, false) }},
	)
}

// copyRows puts the selected (or all shown) rows on the clipboard as TSV.
func (w *window) copyRows(t *ui.Table, selectedOnly bool) {
	var b strings.Builder
	for _, r := range t.Rows(selectedOnly) {
		b.WriteString(strings.Join(r, "\t"))
		b.WriteByte('\n')
	}
	w.app.SetClipboard(b.String())
}

func (w *window) viewMenu() []ui.MenuItem {
	var items []ui.MenuItem
	for i, title := range w.tabs.Titles {
		if i == front {
			var subs []ui.MenuItem
			for j, t := range w.config.Titles {
				subs = append(subs, ui.MenuItem{Label: t, Radio: true, Checked: w.page() == front+j, Do: func() { w.show(front + j) }})
			}
			items = append(items, ui.MenuItem{Label: title, Sub: subs})
			continue
		}
		items = append(items, ui.MenuItem{Label: title, Radio: true, Checked: i == w.tabs.Selected, Do: func() { w.tabs.Select(i) }})
	}
	if t := w.table(); t != nil {
		items = append(items, ui.MenuItem{Separator: true}, ui.MenuItem{Label: "&Columns", Sub: t.ColumnItems()})
	}
	return items
}

// confirmHooks previews `qm install|uninstall` on the Local target (dry run), then
// applies it only if the user confirms. settings.json is backed up by qm itself.
func (w *window) confirmHooks(verb string) {
	t, bin := w.tgt, qmBinary()
	preview, err := runQM(bin, hookArgs(verb, t, true))
	if err != nil {
		w.errMsg = err.Error()
		return
	}
	label := strings.ToUpper(verb[:1]) + verb[1:]
	w.app.Confirm(label+" qm hooks", "Changes to "+filepath.Join(t.Claude, "settings.json")+":\n\n"+preview, label, func() {
		if _, err := runQM(bin, hookArgs(verb, t, false)); err != nil {
			w.errMsg = err.Error()
		}
		w.reload()
	})
}
