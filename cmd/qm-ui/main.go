// qm-ui is the DemiGlass window onto what qm manages: the plugins, skills,
// agents, MCP servers and hooks Claude Code loads, and the delegation log.
// It is read-only except plugin on/off (double-click, Enter or right-click),
// which edits enabledPlugins in settings.json after backing the file up.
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

// kinds are the inventory tabs, in order; the delegation tabs and Policy follow them.
var kinds = []struct{ title, kind string }{
	{"Plugins", inventory.Plugin},
	{"Skills", inventory.Skill},
	{"Agents", inventory.Agent},
	{"MCP servers", inventory.MCP},
	{"Hooks", inventory.Hook},
}

type window struct {
	app             *ui.App
	tabs            ui.Tabs
	menu            ui.MenuBar
	title           ui.TitleBar
	find            ui.Field
	bar             ui.StatusBar
	tables          []ui.Table // one per kind, then delegation, sup, outcomes, rework
	items           []inventory.Item
	rows            [][][4]string
	tiers           []tierRow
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
	status          string          // transient status-bar text, e.g. connecting
}

func claudeDir() string {
	if p := os.Getenv("QM_CLAUDE_DIR"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func (w *window) init() {
	w.find.Placeholder = "Filter"
	w.tabs.Titles = make([]string, 0, len(kinds)+1)
	w.tables = make([]ui.Table, len(kinds)+4)
	w.rows = make([][][4]string, len(kinds))
	for i, k := range kinds {
		i := i
		w.tabs.Titles = append(w.tabs.Titles, k.title)
		w.tables[i] = ui.Table{
			Columns: []ui.Column{
				{Title: "Name", Width: 240},
				{Title: "State", Width: 70},
				{Title: "Source", Width: 360},
				{Title: "Detail", Width: 240},
			},
			Len:         func() int { return len(w.rows[i]) },
			Cell:        func(r, c int) string { return w.rows[i][r][c] },
			Placeholder: "Nothing configured",
			Key:         func(r int) string { return w.rows[i][r][0] },
			Style: func(r, c int) ui.CellStyle {
				if c == 1 && w.rows[i][r][1] == "off" {
					return ui.CellStyle{Fg: ui.RGBA{R: 160, G: 160, B: 160, A: 255}}
				}
				return ui.CellStyle{}
			},
		}
		if k.kind == inventory.Plugin {
			w.tables[i].OnOpen = func(r int) { w.togglePlugin(i, r) }
		}
	}
	d := len(kinds)
	w.tabs.Titles = append(w.tabs.Titles, "Delegation")
	w.tables[d] = ui.Table{
		Columns: []ui.Column{
			{Title: "Tier", Width: 160},
			{Title: "Calls", Width: 80, Align: ui.AlignRight},
			{Title: "Failures", Width: 80, Align: ui.AlignRight},
			{Title: "Skips", Width: 80, Align: ui.AlignRight},
			{Title: "Tokens in", Width: 110, Align: ui.AlignRight},
			{Title: "Tokens out", Width: 110, Align: ui.AlignRight},
		},
		Len:         func() int { return len(w.tiers) },
		Cell:        func(r, c int) string { return w.tiers[r].cells()[c] },
		Placeholder: "No delegation events in the last 14 days",
	}
	w.tabs.Titles = append(w.tabs.Titles, "Sup")
	w.tables[d+1] = ui.Table{
		Columns: []ui.Column{
			{Title: "Sup", Width: 200},
			{Title: "Runs", Width: 80, Align: ui.AlignRight},
			{Title: "Accepted", Width: 90, Align: ui.AlignRight},
			{Title: "Reworked", Width: 90, Align: ui.AlignRight},
			{Title: "Rejected", Width: 90, Align: ui.AlignRight},
		},
		Len:         func() int { return len(w.sups) },
		Cell:        func(r, c int) string { return w.sups[r].cells()[c] },
		Placeholder: "No delegation runs in the last 14 days",
	}
	w.tabs.Titles = append(w.tabs.Titles, "Outcomes")
	w.tables[d+2] = ui.Table{
		Columns: []ui.Column{
			{Title: "Time", Width: 130},
			{Title: "ID", Width: 120},
			{Title: "Tier", Width: 90},
			{Title: "Class", Width: 100},
			{Title: "Sup", Width: 100},
			{Title: "Outcome", Width: 80},
			{Title: "Method", Width: 80},
			{Title: "Verified", Width: 70},
			{Title: "Check by", Width: 90},
		},
		Len:         func() int { return len(w.outcomes) },
		Cell:        func(r, c int) string { return w.outcomes[r].cells()[c] },
		Placeholder: "No outcomes reported in the last 14 days",
	}
	w.tabs.Titles = append(w.tabs.Titles, "Rework")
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
	w.tabs.Titles = append(w.tabs.Titles, "Policy")
	w.simTool.Text = "Bash"
	w.simTool.Placeholder = "Tool"
	w.simArg.Placeholder = "Command (Bash) or file path"
	w.simTool.OnEnter, w.simArg.OnEnter = w.runSim, w.runSim
	w.title = ui.TitleBar{Menu: &w.menu, Tip: "Quartermaster"}
	for i := range w.tables {
		i := i
		w.tables[i].OnMenu = func(r int) []ui.MenuItem { return w.rowMenu(i, r) }
	}
	w.tgt = localTarget()
	w.reload()
	w.discover()
}

// policyTab is the index of the Policy tab, which has no table.
func policyTab() int { return len(kinds) + 4 }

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
	c.Field(&w.simTool, x, y, min(c.Cols(120, 14), r.W-2*c.Cols(8, 1)))
	y += rh
	c.Field(&w.simArg, x, y, r.W-2*c.Cols(8, 1))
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
	items  []inventory.Item
	ev     []dlog.Event
	errMsg string
}

// scan reads the target's inventory and delegation log. Safe off the UI thread.
func scan(t target.Target) scanned {
	var s scanned
	items, err := inventory.Scan(t.Claude)
	if err != nil {
		s.errMsg = err.Error()
	}
	s.items = items
	ev, err := dlog.ReadAll(t.Log)
	if err != nil && s.errMsg == "" {
		s.errMsg = err.Error()
	}
	s.ev = dlog.Since(ev, time.Now().AddDate(0, 0, -14).Unix())
	return s
}

// apply publishes a scan into the tables. UI thread only.
func (w *window) apply(s scanned) {
	w.errMsg = s.errMsg
	w.items = s.items
	for i, k := range kinds {
		w.rows[i] = itemRows(s.items, k.kind)
		w.tables[i].Refresh()
	}
	w.tiers = tierRows(s.ev)
	w.sups = supRows(s.ev)
	w.outcomes = outcomeRows(s.ev)
	w.reworks = reworkRows(s.ev)
	w.coverage = coverage(s.ev)
	for i := len(kinds); i < len(w.tables); i++ {
		w.tables[i].Refresh()
	}
	w.loaded = time.Now()
}

// reload rescans the current target and blocks until done.
func (w *window) reload() { w.apply(scan(w.tgt)) }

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
			if w.tgt.Name == t.Name {
				w.apply(s)
			} else {
				w.reloadAsync()
			}
		})
	}()
}

// togglePlugin flips one plugin in settings.json (backed up first), then rescans.
func (w *window) togglePlugin(tab, row int) {
	r := w.rows[tab][row]
	err := install.SetPlugin(filepath.Join(w.tgt.Claude, "settings.json"), w.tgt.State, r[0], r[1] == "off", time.Now())
	w.reload()
	if err != nil {
		w.errMsg = err.Error()
	}
}

// HitTest is the window's ui.Config.HitTest: the menu row doubles as the title bar.
func (w *window) HitTest(x, y int32) int { return w.title.HitTest(x, y) }

func (w *window) Draw(c *ui.Canvas, r ui.Rect) {
	w.menu.Menus = w.menus()
	th := c.Rows(36, 1)
	w.title.Draw(c, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: th})
	r = ui.Rect{X: r.X, Y: r.Y + th, W: r.W, H: r.H - th}
	h := w.bar.Height(c)
	fh := c.RowHeight() + c.Rows(8, 0)
	parts := ui.Down(r, 0, ui.Flex(1), ui.Fixed(h))
	body := w.tabs.Draw(c, parts[0])

	if w.tabs.Selected == policyTab() {
		w.drawPolicy(c, body)
		w.bar.Sections = []ui.StatusSection{{Text: "qm policy simulate: dry run, nothing is logged"}}
		w.bar.Draw(c, parts[1])
		return
	}
	rows := ui.Down(body, 0, ui.Fixed(fh), ui.Flex(1))
	c.Field(&w.find, rows[0].X+c.Cols(8, 1), rows[0].Y+c.Rows(4, 0), min(c.Cols(240, 30), rows[0].W-2*c.Cols(8, 1)))
	t := &w.tables[w.tabs.Selected]
	t.SetFilter(w.find.Text)
	t.Draw(c, rows[1].Inset(c.Px(8)))

	status := fmt.Sprintf("%d shown, updated %s", t.Shown(), w.loaded.Format("15:04:05"))
	if w.tabs.Selected == len(kinds)+2 {
		status += ", " + w.coverage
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

func (w *window) Event(e ui.Event) bool {
	if w.menu.Event(e) {
		return true
	}
	if e.Kind == ui.EventKey && e.Key == ui.KeyF5 {
		w.reloadAsync()
		return true
	}
	if w.tabs.Event(e) {
		return true
	}
	return w.tabs.Selected < len(w.tables) && w.tables[w.tabs.Selected].Event(e)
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
		Size:    ui.Size{W: 900, H: 520},
		MinSize: ui.Size{W: 480, H: 280},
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
