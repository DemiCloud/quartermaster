// Package lintctx measures agent context files (CLAUDE.md, AGENTS.md) against
// a size budget and finds lines duplicated across files.
package lintctx

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Limits are per-file budgets; zero disables a check.
type Limits struct {
	MaxLines int
	MaxBytes int
}

// Result holds a file's size and the budgets it exceeds.
type Result struct {
	Path    string
	Lines   int
	Words   int
	Bytes   int
	Reasons []string
}

// Check measures path against lim.
func Check(path string, lim Limits) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	s := string(data)
	lines := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		lines++
	}
	res := Result{Path: path, Lines: lines, Words: len(strings.Fields(s)), Bytes: len(data)}
	if lim.MaxLines > 0 && res.Lines > lim.MaxLines {
		res.Reasons = append(res.Reasons, fmt.Sprintf("lines %d > %d", res.Lines, lim.MaxLines))
	}
	if lim.MaxBytes > 0 && res.Bytes > lim.MaxBytes {
		res.Reasons = append(res.Reasons, fmt.Sprintf("bytes %d > %d", res.Bytes, lim.MaxBytes))
	}
	return res, nil
}

// Dup is a line that appears in several files.
type Dup struct {
	Line  string
	Files []string
}

// Dups returns normalized lines found in at least min different files.
// Short lines, headings, code fences and table separators are ignored.
func Dups(paths []string, min int) ([]Dup, error) {
	seen := map[string]map[string]bool{}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.Join(strings.Fields(sc.Text()), " ")
			if len(line) < 20 || strings.HasPrefix(line, "#") ||
				strings.HasPrefix(line, "```") || isTableSeparator(line) {
				continue
			}
			if seen[line] == nil {
				seen[line] = map[string]bool{}
			}
			seen[line][p] = true
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	var out []Dup
	for line, set := range seen {
		if len(set) < min {
			continue
		}
		d := Dup{Line: line}
		for p := range set {
			d.Files = append(d.Files, p)
		}
		sort.Strings(d.Files)
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Files) != len(out[j].Files) {
			return len(out[i].Files) > len(out[j].Files)
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

func isTableSeparator(line string) bool {
	if !strings.Contains(line, "|") {
		return false
	}
	return strings.Trim(line, "|-: ") == ""
}
