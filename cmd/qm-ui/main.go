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

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/demicloud/quartermaster/internal/dlog"
	"github.com/demicloud/quartermaster/internal/install"
	"github.com/demicloud/quartermaster/internal/inventory"
	"github.com/demicloud/quartermaster/internal/version"
)

// kinds are the inventory tabs, in order; the Delegation tab follows them.
var kinds = []struct{ title, kind string }{
	{"Plugins", inventory.Plugin},
	{"Skills", inventory.Skill},
	{"Agents", inventory.Agent},
	{"MCP servers", inventory.MCP},
	{"Hooks", inventory.Hook},
}

type window struct {
	app    *ui.App
	tabs   ui.Tabs
	find   ui.Field
	bar    ui.StatusBar
	tables []ui.Table // one per kind, then delegation
	items  []inventory.Item
	rows   [][][4]string
	tiers  []tierRow
	errMsg string
	loaded time.Time
}

func claudeDir() string {
	if p := os.Getenv("QM_CLAUDE_DIR"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// stateDir matches qm's own state directory (QM_STATE, XDG_STATE_HOME).
func stateDir() string {
	if p := os.Getenv("QM_STATE"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "quartermaster")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "quartermaster")
}

func (w *window) init() {
	w.find.Placeholder = "Filter"
	w.tabs.Titles = make([]string, 0, len(kinds)+1)
	w.tables = make([]ui.Table, len(kinds)+1)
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
			t := &w.tables[i]
			t.OnOpen = func(r int) { w.togglePlugin(i, r) }
			t.OnMenu = func(r int) []ui.MenuItem {
				if r < 0 {
					return nil
				}
				label := "Disable"
				if w.rows[i][r][1] == "off" {
					label = "Enable"
				}
				return []ui.MenuItem{{Label: label, Do: func() { w.togglePlugin(i, r) }}}
			}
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
	w.reload()
}

// reload rescans the config directory and the delegation log.
func (w *window) reload() {
	w.errMsg = ""
	items, err := inventory.Scan(claudeDir())
	if err != nil {
		w.errMsg = err.Error()
	}
	w.items = items
	for i, k := range kinds {
		w.rows[i] = itemRows(items, k.kind)
		w.tables[i].Refresh()
	}
	ev, err := dlog.ReadAll(dlog.DefaultPath())
	if err != nil && w.errMsg == "" {
		w.errMsg = err.Error()
	}
	w.tiers = tierRows(dlog.Since(ev, time.Now().AddDate(0, 0, -14).Unix()))
	w.tables[len(kinds)].Refresh()
	w.loaded = time.Now()
}

// togglePlugin flips one plugin in settings.json (backed up first), then rescans.
func (w *window) togglePlugin(tab, row int) {
	r := w.rows[tab][row]
	err := install.SetPlugin(filepath.Join(claudeDir(), "settings.json"), stateDir(), r[0], r[1] == "off", time.Now())
	w.reload()
	if err != nil {
		w.errMsg = err.Error()
	}
}

func (w *window) Draw(c *ui.Canvas, r ui.Rect) {
	h := w.bar.Height(c)
	fh := c.RowHeight() + c.Rows(8, 0)
	parts := ui.Down(r, 0, ui.Flex(1), ui.Fixed(h))
	body := w.tabs.Draw(c, parts[0])

	rows := ui.Down(body, 0, ui.Fixed(fh), ui.Flex(1))
	c.Field(&w.find, rows[0].X+c.Cols(8, 1), rows[0].Y+c.Rows(4, 0), min(c.Cols(240, 30), rows[0].W-2*c.Cols(8, 1)))
	t := &w.tables[w.tabs.Selected]
	t.SetFilter(w.find.Text)
	t.Draw(c, rows[1].Inset(c.Px(8)))

	status := fmt.Sprintf("%d shown, updated %s", t.Shown(), w.loaded.Format("15:04:05"))
	if w.errMsg != "" {
		status = w.errMsg
	}
	w.bar.Sections = []ui.StatusSection{{Text: status}}
	w.bar.Draw(c, parts[1])
}

func (w *window) Event(e ui.Event) bool {
	return w.tabs.Event(e) || w.tables[w.tabs.Selected].Event(e)
}

const usage = `qm-ui - DemiGlass window onto qm's inventory and delegation log
usage: qm-ui [--help] [--version]
  -h, --help      show this help
      --version   print version
`

func main() {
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
	})
	stop := w.app.Every(5*time.Second, w.reload)
	defer stop()
	w.app.Post(func() { w.app.Show() })
	if err := w.app.Run(); err != nil {
		log.Fatal(err)
	}
}
