// Package transcript totals Claude Code token usage from session transcripts
// (~/.claude/projects/**/*.jsonl). It reads only the usage fields and the
// model name; message content is never decoded into memory or returned.
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Row is the usage of one model, split into main-session and subagent calls.
// In is uncached input; CacheWrite and CacheRead are prompt-cache tokens.
type Row struct {
	Model                          string
	Sub                            bool
	Msgs                           int64
	In, CacheWrite, CacheRead, Out int64
}

type record struct {
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			In         int64 `json:"input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
			Out        int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type entry struct {
	model           string
	sub             bool
	in, cw, cr, out int64
}

var usageKey = []byte(`"usage"`)

// Scan totals usage under root for messages stamped at or after since. A
// transcript logs the same message several times while it streams, so each
// message id counts once (the record with the most output tokens). Files
// untouched since the cutoff are skipped. Unreadable files are ignored: this
// is telemetry and must not fail a report.
func Scan(root string, since time.Time) ([]Row, error) {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	byID := map[string]entry{}
	var anon []entry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		if info, err := d.Info(); err != nil || info.ModTime().Before(since) {
			return nil
		}
		sub := strings.Contains(filepath.ToSlash(path), "/subagents/")
		scanFile(path, since, sub, byID, &anon)
		return nil
	})
	if err != nil {
		return nil, err
	}
	type key struct {
		model string
		sub   bool
	}
	agg := map[key]*Row{}
	add := func(e entry) {
		k := key{e.model, e.sub}
		r := agg[k]
		if r == nil {
			r = &Row{Model: e.model, Sub: e.sub}
			agg[k] = r
		}
		r.Msgs++
		r.In += e.in
		r.CacheWrite += e.cw
		r.CacheRead += e.cr
		r.Out += e.out
	}
	for _, e := range byID {
		add(e)
	}
	for _, e := range anon {
		add(e)
	}
	rows := make([]Row, 0, len(agg))
	for _, r := range agg {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Sub != rows[j].Sub {
			return !rows[i].Sub
		}
		if rows[i].Out != rows[j].Out {
			return rows[i].Out > rows[j].Out
		}
		return rows[i].Model < rows[j].Model
	})
	return rows, nil
}

func scanFile(path string, since time.Time, sub bool, byID map[string]entry, anon *[]entry) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, usageKey) {
			var r record
			if json.Unmarshal(line, &r) == nil && r.Message.Usage != nil {
				u := r.Message.Usage
				ts, perr := time.Parse(time.RFC3339Nano, r.Timestamp)
				if perr == nil && !ts.Before(since) && (u.In|u.CacheWrite|u.CacheRead|u.Out) != 0 {
					e := entry{r.Message.Model, sub || r.IsSidechain, u.In, u.CacheWrite, u.CacheRead, u.Out}
					if r.Message.ID == "" {
						*anon = append(*anon, e)
					} else if old, ok := byID[r.Message.ID]; !ok || e.out >= old.out {
						byID[r.Message.ID] = e
					}
				}
			}
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			return
		}
	}
}
