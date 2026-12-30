// qm-ui is the DemiGlass window onto what qm manages: an overview, editors
// for the ladder's tiers and endpoints, the hooks, plugins, skills, agents and
// MCP servers Claude Code loads, and the delegation log. Items open in dialogs
// that explain them, switch them on and off or edit their files; every write is backed up first.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/install"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/target"
	"github.com/demicloud/quartermaster/internal/version"
)

// Pages are numbered flat: these, then one table per inventory kind, the four
// log tables, and Simulate. The tab bar holds these and Simulate: the inventory
// tables are sub-tabs of the Config tab and the log tables of the History tab.
const (
	tabOverview = iota
	tabTiers
	tabEndpoints
	front // the first inventory page, and the Config tab's place in the tab bar
)

// Places in the tab bar after Config.
const (
	tabHistory = front + 1 + iota
	tabSimulate
)

var kinds = []struct{ title, kind string }{
	{"Hooks", inventory.Hook},
	{"Plugins", inventory.Plugin},
	{"Skills", inventory.Skill},
	{"Agents", inventory.Agent},
	{"MCP servers", inventory.MCP},
	{"Files", inventory.File},
}

var logTables = []struct{ title, help string }{
	{"Delegation", "Work handed to each tier. Tokens in and out are what that tier's model read and wrote; only rows marked yes under Claude quota use your Claude quota."},
	{"Supervisors", "Delegations grouped by the model that handed the work out, as that caller reported it. \"(not reported)\" means it did not say."},
	{"Outcomes", "What became of delegated work, as reported back: accepted, reworked or rejected."},
	{"Rework", "Guesses only: a file a subagent edited that the main session then edited again."},
}

var kindTabHelp = map[string]string{
	inventory.Hook:   "Commands Claude Code runs automatically. Open one to see what it does; disable any of them here.",
	inventory.Plugin: kindHelp[inventory.Plugin],
	inventory.Skill:  kindHelp[inventory.Skill],
	inventory.Agent:  kindHelp[inventory.Agent],
	inventory.MCP:    kindHelp[inventory.MCP],
	inventory.File:   "Claude Code's config and instruction files. Open one to read or edit it.",
}

func tableTitle(i int) string {
	if i < len(kinds) {
		return kinds[i].title
	}
	return logTables[i-len(kinds)].title
}

func tableHelp(i int) string {
	if i < len(kinds) {
		return kindTabHelp[kinds[i].kind]
	}
	return logTables[i-len(kinds)].help
}

type window struct {
	app             *ui.App
	tabs            ui.Tabs
	history, config ui.Tabs // the sub-tabs of the History and Config tabs
	charts          charts
	menu            ui.MenuBar
	title           ui.TitleBar
	find            ui.Field
	bar             ui.StatusBar
	tables          []ui.Table // one per kind, then delegation, sup, outcomes, rework
	items           []inventory.Item
	rows            [][][4]string
	rowItems        [][]inventory.Item // the item behind each row of rows
	tiers           []tierRow          // by the name logged, for History
	steps           []tierRow          // by ladder step, for the Overview
	ev              []dlog.Event
	sups            []supRow
	outcomes        []outcomeRow
	reworks         []reworkRow
	coverage        string
	simTool, simArg ui.Field
	simOut          string
	simFail         bool
	errMsg          string
	loaded          time.Time
	tgt             target.Target
	targets         []target.Target // WSL distros; Local is implicit
	scanning        bool            // a background rescan is running
	stale           bool            // files changed while it ran
	status          string          // transient status-bar text, e.g. connecting
	hookInfo        map[string]hookInfo
	findings        []install.Finding
	doc             *ladderDoc // nil when ladder.toml does not load
	docErr          string
	saveErr         string // why the last edit is not on disk
	ed              editors
	scroll          ui.ScrollView // the Overview page
}

func claudeDir() string {
	if p := os.Getenv("QM_CLAUDE_DIR"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func init() {
	install.ReadFile, install.WriteFile = readFile, writeFile
}

func (w *window) init() {
	w.find.Placeholder = "Filter"
	w.tabs.Titles = []string{"Overview", "Delegation Ladder", "Endpoints", "Config", "History", "Simulate"}
	w.initEditors()
	w.tables = make([]ui.Table, len(kinds)+4)
	w.rows = make([][][4]string, len(kinds))
	w.rowItems = make([][]inventory.Item, len(kinds))
	for i, k := range kinds {
		i := i
		w.config.Titles = append(w.config.Titles, k.title)
		w.tables[i] = ui.Table{
			Columns: []ui.Column{
				{Title: "Name", Width: 240},
				{Title: "State", Width: 80},
				{Title: "Source", Width: 360},
				{Title: "Detail", Width: 400},
			},
			Len:         func() int { return len(w.rows[i]) },
			Cell:        func(r, c int) string { return w.rows[i][r][c] },
			Placeholder: "Nothing configured",
			Key:         func(r int) string { return hookKey(w.rowItems[i][r]) },
			Style: func(r, c int) ui.CellStyle {
				if w.rows[i][r][1] == "disabled" {
					return ui.CellStyle{Fg: ui.RGBA{R: 140, G: 140, B: 140, A: 255}}
				}
				return ui.CellStyle{}
			},
		}
		w.tables[i].OnActivate = func(r int) { w.open(i, r) }
		if k.kind == inventory.Hook {
			w.tables[i].Columns = []ui.Column{
				{Title: "Hook", Width: 180},
				{Title: "State", Width: 80},
				{Title: "Runs when", Width: 330},
				{Title: "What it does", Width: 480},
			}
		}
	}
	d := len(kinds)
	for _, t := range logTables {
		w.history.Titles = append(w.history.Titles, t.title)
	}
	w.tables[d] = ui.Table{
		Columns: []ui.Column{
			{Title: "Tier", Width: 160},
			{Title: "Claude quota", Width: 110},
			{Title: "Calls", Width: 80, Align: ui.AlignRight},
			{Title: "Failures", Width: 80, Align: ui.AlignRight},
			{Title: "Skips", Width: 80, Align: ui.AlignRight},
			{Title: "Tokens in", Width: 110, Align: ui.AlignRight},
			{Title: "Tokens out", Width: 110, Align: ui.AlignRight},
		},
		Len: func() int { return len(w.tiers) },
		Cell: func(r, c int) string {
			switch {
			case c == 1:
				return w.paidBy(w.tiers[r].Tier)
			case c > 1:
				c--
			}
			return w.tiers[r].cells()[c]
		},
		Placeholder: "No delegation events in the last 14 days",
	}
	w.tables[d+1] = ui.Table{
		Columns: []ui.Column{
			{Title: "Supervisor", Width: 200},
			{Title: "Runs", Width: 80, Align: ui.AlignRight},
			{Title: "Accepted", Width: 90, Align: ui.AlignRight},
			{Title: "Reworked", Width: 90, Align: ui.AlignRight},
			{Title: "Rejected", Width: 90, Align: ui.AlignRight},
		},
		Len: func() int { return len(w.sups) },
		Cell: func(r, c int) string {
			if v := w.sups[r].cells()[c]; c > 0 || v != "-" {
				return v
			}
			return "(not reported)"
		},
		Placeholder: "No delegation runs in the last 14 days",
	}
	w.tables[d+2] = ui.Table{
		Columns: []ui.Column{
			{Title: "Time", Width: 130},
			{Title: "ID", Width: 120},
			{Title: "Tier", Width: 90},
			{Title: "Class", Width: 100},
			{Title: "Supervisor", Width: 100},
			{Title: "Outcome", Width: 80},
			{Title: "Method", Width: 80},
			{Title: "Verified", Width: 70},
			{Title: "Check by", Width: 90},
		},
		Len:         func() int { return len(w.outcomes) },
		Cell:        func(r, c int) string { return w.outcomes[r].cells()[c] },
		Placeholder: "No outcomes reported in the last 14 days",
	}
	w.tables[d+3] = ui.Table{
		Columns: []ui.Column{
			{Title: "Time", Width: 130},
			{Title: "Agent ID", Width: 240},
			{Title: "Matched", Width: 80},
			{Title: "Rule", Width: 140},
		},
		Len:         func() int { return len(w.reworks) },
		Cell:        func(r, c int) string { return w.reworks[r].cells()[c] },
		Placeholder: "No inferred rework signals in the last 14 days",
	}
	w.initCharts()
	w.simTool.Text = "Bash"
	w.simTool.Placeholder = "Tool"
	w.simArg.Placeholder = "Command (Bash) or file path"
	w.simTool.OnEnter, w.simArg.OnEnter = w.runSim, w.runSim
	w.title = ui.TitleBar{Menu: &w.menu, Tip: "Quartermaster"}
	for i := range w.tables {
		i := i
		w.tables[i].OnMenu = func(r int) []ui.MenuItem { return w.rowMenu(i, r) }
		if i >= len(kinds) {
			w.tables[i].OnActivate = func(r int) { w.openRecord(i, r) }
		}
	}
	w.tgt = localTarget()
	w.reload()
	w.discover()
}

// page is the shown page's number.
func (w *window) page() int {
	logs := front + len(kinds) // the first log table's page
	switch s := w.tabs.Selected; {
	case s == tabHistory:
		return logs + w.history.Selected
	case s < front:
		return s
	case s == front:
		return front + w.config.Selected
	default:
		return logs + len(logTables) // Simulate
	}
}

// show switches to page p.
func (w *window) show(p int) {
	logs := front + len(kinds)
	switch {
	case p < front:
		w.tabs.Select(p)
	case p < logs:
		w.config.Select(p - front)
		w.tabs.Select(front)
	case p < logs+len(logTables):
		w.history.Select(p - logs)
		w.tabs.Select(tabHistory)
	default:
		w.tabs.Select(tabSimulate)
	}
}

// subTabs is the second tab bar of the shown tab, or nil.
func (w *window) subTabs() *ui.Tabs {
	switch w.tabs.Selected {
	case tabHistory:
		return &w.history
	case front:
		return &w.config
	}
	return nil
}

// tableIdx is the table behind the shown page, or -1 if it has none.
func (w *window) tableIdx() int {
	if i := w.page() - front; i >= 0 && i < len(w.tables) {
		return i
	}
	return -1
}

// runSim dry-runs the hooks on the typed tool call via `qm policy simulate`.
func (w *window) runSim() {
	out, err := w.simulate(w.simTool.Text, w.simArg.Text)
	w.simOut, w.simFail = out, err != nil
	if err != nil {
		w.simOut = err.Error()
	}
}

// drawPolicy draws the simulate form: tool and argument fields, a Run
// button and the verdict.
func (w *window) drawPolicy(c *ui.Canvas, r ui.Rect) {
	x, y := r.X+c.Cols(8, 1), r.Y+c.Rows(8, 1)
	rh := c.RowHeight() + c.Rows(8, 0)
	y = text(c, "Try a tool call against the hooks: would it be allowed or denied? Nothing is run or logged.", x, y, r.W-2*c.Cols(8, 1), c.Theme().Muted) + c.Rows(8, 0)
	w.simTool.Draw(c, x, y, min(c.Cols(120, 14), r.W-2*c.Cols(8, 1)))
	y += rh
	w.simArg.Draw(c, x, y, r.W-2*c.Cols(8, 1))
	y += rh
	c.Button("Simulate", x, y, 0, w.runSim)
	y += rh
	col := ui.RGBA{R: 200, G: 200, B: 200, A: 255}
	if w.simFail {
		col = ui.RGBA{R: 220, G: 90, B: 90, A: 255}
	}
	for _, line := range c.Wrap(w.simOut, r.W-2*c.Cols(8, 1), 13) {
		c.Text(line, x, y, 13, false, col)
		y += rh
	}
}

// scanned is one rescan's result, gathered without touching window state.
type scanned struct {
	items    []inventory.Item
	ev       []dlog.Event
	errMsg   string
	hooks    map[string]hookInfo
	findings []install.Finding
	doc      *ladderDoc
	docErr   string
}

// scan reads the target's inventory and delegation log. Safe off the UI thread.
func scan(t target.Target) scanned {
	var s scanned
	items, err := inventory.Scan(t.Claude)
	if err != nil {
		s.errMsg = err.Error()
	}
	if parked, err := install.DisabledHooks(t.State); err == nil {
		items = withDisabledHooks(items, parked, filepath.Join(t.Claude, "settings.json"))
	}
	s.items = items
	s.hooks = map[string]hookInfo{}
	sp := filepath.Join(t.Claude, "settings.json")
	for _, it := range kindItems(items, inventory.Hook) {
		matcher, command, err := resolveHook(sp, t.State, it)
		if err != nil {
			command = it.Detail
		}
		s.hooks[hookKey(it)] = describeHook(it.Name, matcher, command)
	}
	if fileExists(sp) {
		s.findings, _ = install.Doctor(sp, t.State)
	}
	ev, err := dlog.ReadAll(t.Log)
	if err != nil && s.errMsg == "" {
		s.errMsg = err.Error()
	}
	s.ev = dlog.Since(ev, firstDay(time.Now()).Unix())
	if d, err := loadLadder(t.Ladder); err != nil {
		s.docErr = err.Error()
	} else {
		s.doc = d
	}
	return s
}

// apply publishes a scan into the tables. UI thread only.
func (w *window) apply(s scanned) {
	w.errMsg = s.errMsg
	w.items = s.items
	w.hookInfo, w.findings = s.hooks, s.findings
	w.setDoc(s.doc, s.docErr)
	for i, k := range kinds {
		w.rows[i] = itemRows(s.items, k.kind)
		w.rowItems[i] = kindItems(s.items, k.kind)
		if k.kind == inventory.Hook {
			for r, it := range w.rowItems[i] {
				h := s.hooks[hookKey(it)]
				w.rows[i][r] = [4]string{h.Name, stateOf(it), h.When, h.Does}
			}
		}
		w.tables[i].Refresh()
	}
	w.tiers = tierRows(s.ev)
	w.sups = supRows(s.ev)
	w.outcomes = outcomeRows(s.ev)
	w.reworks = reworkRows(s.ev)
	w.coverage = coverage(s.ev)
	w.loaded = time.Now()
	w.ev = s.ev
	w.regroup()
	for i := len(kinds); i < len(w.tables); i++ {
		w.tables[i].Refresh()
	}
}

// reload rescans the current target and blocks until done.
func (w *window) reload() { w.apply(scan(w.tgt)) }

// changed rescans after a write.
func (w *window) changed() {
	w.stale = w.scanning
	w.reloadAsync()
}

// reloadAsync rescans in the background for WSL targets, whose files sit behind
// slow UNC reads. One scan runs at a time, and a result for a target that is no
// longer selected is dropped.
func (w *window) reloadAsync() {
	if w.tgt.Kind != target.WSL {
		w.reload()
		return
	}
	if w.scanning {
		return
	}
	w.scanning = true
	t := w.tgt
	go func() {
		s := scan(t)
		w.app.Post(func() {
			w.scanning = false
			if w.tgt.Name == t.Name && !w.stale {
				w.apply(s)
			} else {
				w.stale = false
				w.reloadAsync()
			}
		})
	}()
}

// item is the inventory item behind row of inventory tab tab.
func (w *window) item(tab, row int) (inventory.Item, bool) {
	if tab >= len(kinds) || row < 0 || row >= len(w.rowItems[tab]) {
		return inventory.Item{}, false
	}
	return w.rowItems[tab][row], true
}

// toggle switches one item on or off in the target's settings.json
// (backed up first), rescans and reports the result.
func (w *window) toggle(it inventory.Item) {
	if !canToggle(it.Kind) {
		return
	}
	on := !it.Enabled
	verb := map[bool]string{true: "Enabled", false: "Disabled"}[on]
	if err := setEnabled(w.tgt, it, on, time.Now()); err != nil {
		w.app.Alert("Cannot change "+it.Name, err.Error())
		return
	}
	w.changed()
	w.app.Toast(verb + " " + it.Kind + " " + it.Name)
}

// HitTest is the window's ui.Config.HitTest: the menu row doubles as the title bar.
func (w *window) HitTest(x, y int32) ui.HitRegion { return w.title.HitTest(x, y) }

func (w *window) Draw(c *ui.Canvas, r ui.Rect) {
	w.menu.Menus = w.menus()
	th := c.Rows(36, 1)
	w.title.Draw(c, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: th})
	r = ui.Rect{X: r.X, Y: r.Y + th, W: r.W, H: r.H - th}
	parts := ui.Down(r, 0, ui.Flex(1), ui.Fixed(w.bar.Height(c)))
	body := w.tabs.Draw(c, parts[0])
	if sub := w.subTabs(); sub != nil {
		body = sub.Draw(c, body)
	}

	status := "Updated " + w.loaded.Format("15:04:05") + " from " + w.tgt.Name
	switch i := w.tableIdx(); {
	case i >= 0:
		status = w.drawTable(c, body, i)
	case w.page() == tabOverview:
		w.drawOverview(c, body)
	case w.tabs.Selected == tabTiers:
		w.drawTiers(c, body)
	case w.tabs.Selected == tabEndpoints:
		w.drawEndpoints(c, body)
	default:
		w.drawPolicy(c, body)
		status = "qm policy simulate: dry run, nothing is logged"
	}
	if w.status != "" {
		status = w.status
	}
	if w.errMsg != "" {
		status = w.errMsg
	}
	w.bar.Sections = []ui.StatusSection{{Text: status}}
	w.bar.Draw(c, parts[1])
}

// drawTable draws table i under its description and toolbar and returns the
// status text.
func (w *window) drawTable(c *ui.Canvas, body ui.Rect, i int) string {
	pad := c.Cols(8, 1)
	x, width := body.X+pad, body.W-2*pad
	y := text(c, tableHelp(i), x, body.Y+c.Rows(8, 0), width, c.Theme().Muted) + c.Rows(4, 0)
	t := &w.tables[i]
	t.SetFilter(w.find.Text)
	fw := min(c.Cols(240, 30), width/2)
	w.find.Draw(c, x, y, fw)

	row := -1
	if len(t.Selected()) > 0 {
		row = t.Cursor()
	}
	var open, flip func()
	label := "Disable"
	if row >= 0 {
		open = func() { w.openRecord(i, row) }
		if it, ok := w.item(i, row); ok {
			open = func() { w.open(i, row) }
			if canToggle(it.Kind) {
				flip = func() { w.toggle(it) }
			}
			if !it.Enabled {
				label = "Enable"
			}
		}
	}
	bs := []button{{"Open", 0, open}}
	if i < len(kinds) && canToggle(kinds[i].kind) {
		bs = append(bs, button{label, 0, flip})
	}
	buttons(c, x+fw+c.Cols(12, 1), y, bs...)
	y += c.RowHeight() + c.Rows(12, 0)
	t.Draw(c, ui.Rect{X: x, Y: y, W: width, H: body.Y + body.H - y - pad})

	status := fmt.Sprintf("%d shown, updated %s", t.Shown(), w.loaded.Format("15:04:05"))
	if i == len(kinds)+2 {
		status += ", " + w.coverage
	}
	return status
}

func (w *window) Event(e ui.Event) bool {
	if w.menu.Event(e) {
		return true
	}
	if e.Kind == ui.EventKey && e.Key == ui.KeyF5 {
		w.reloadAsync()
		return true
	}
	if e.Kind == ui.EventKey && e.Ctrl && !e.Shift && !e.Alt {
		switch e.Key {
		case ui.KeyF:
			if w.table() != nil {
				w.app.Focus(&w.find)
				return true
			}
		case ui.KeyE:
			if t := w.table(); t != nil && len(t.Selected()) > 0 {
				if it, ok := w.item(w.tableIdx(), t.Cursor()); ok {
					w.toggle(it)
					return true
				}
			}
		}
	}
	if w.tabs.Event(e) {
		return true
	}
	if sub := w.subTabs(); sub != nil && sub.Event(e) {
		return true
	}
	switch i := w.tableIdx(); {
	case i >= 0:
		return w.tables[i].Event(e)
	case w.page() == tabOverview:
		return w.scroll.Event(e) || w.charts.event(e)
	case w.tabs.Selected == tabTiers || w.tabs.Selected == tabEndpoints:
		return w.editorEvent(w.tabs.Selected, e)
	}
	return false
}

const usage = `qm-ui - DemiGlass window onto qm's inventory and delegation log
usage: qm-ui [--help] [--version]
  -h, --help      show this help
      --version   print version
`

func main() {
	demibase.AttachConsole()
	if d, err := demibase.Find("qm-ui"); err == nil && d.Logs != "" {
		if stop, err := demibase.CaptureCrashes(filepath.Join(d.Logs, "crash.log")); err == nil {
			defer stop()
		}
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Print(usage)
		case "--version":
			fmt.Println(version.Print())
		default:
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		return
	}
	w := &window{}
	w.init()
	w.app = ui.New(ui.Config{
		Title:   "Quartermaster",
		Size:    ui.Size{W: 1200, H: 780},
		MinSize: ui.Size{W: 1100, H: 560},
		Root:    w,
		Hidden:  true,

		Borderless: true,
		HitTest:    w.HitTest,
	})
	stop := w.app.Every(5*time.Second, func() {
		if w.due(time.Now()) {
			w.reloadAsync()
		}
	})
	defer stop()
	w.app.Post(func() { w.app.Show() })
	if err := w.app.Run(); err != nil {
		log.Fatal(err)
	}
}
