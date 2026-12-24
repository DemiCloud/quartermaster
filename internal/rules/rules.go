// Package rules maps file paths to per-language rule files and tracks which
// languages a session has already been shown. Config lives in
// ~/.config/quartermaster/rules.toml (language -> globs) with one markdown
// file per language in rules/<lang>.md.
package rules

import (
	"errors"
	"fmt"
	demibase "github.com/DemiCloud/DemiBase"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// Config maps a language name to the globs of files it covers.
type Config struct {
	Languages map[string][]string `toml:"languages"`
}

// Dir returns the quartermaster config directory.
func Dir() string {
	if v := os.Getenv("QM_RULES_DIR"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if d, err := demibase.Find("quartermaster"); err == nil && d.Config != "" {
			return d.Config
		}
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "quartermaster")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".config", "quartermaster")
	}
	return filepath.Join(home, ".config", "quartermaster")
}

// Load reads dir/rules.toml. A missing file is an empty config.
func Load(dir string) (Config, error) {
	var c Config
	b, err := os.ReadFile(filepath.Join(dir, "rules.toml"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := toml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("rules: %w", err)
	}
	return c, nil
}

// Save writes c to dir/rules.toml.
func Save(dir string, c Config) error {
	b, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "rules.toml"), b, 0o644)
}

// Names returns the configured language names, sorted.
func (c Config) Names() []string {
	out := make([]string, 0, len(c.Languages))
	for l := range c.Languages {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// Match returns the language whose globs match path, or "". Globs without a
// slash match the base name; others match the whole path. Languages are tried
// in sorted order so the result is stable.
func (c Config) Match(path string) string {
	base := filepath.Base(path)
	for _, lang := range c.Names() {
		for _, g := range c.Languages[lang] {
			target := path
			if !strings.Contains(g, "/") {
				target = base
			}
			if ok, _ := filepath.Match(g, target); ok {
				return lang
			}
		}
	}
	return ""
}

// FilePath is where a language's rule text lives.
func FilePath(dir, lang string) string {
	return filepath.Join(dir, "rules", lang+".md")
}

// Text returns the rule text for lang, or "" if there is none.
func Text(dir, lang string) string {
	b, err := os.ReadFile(FilePath(dir, lang))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Seen reports whether lang was already shown in session, recording it if not.
// state is a directory outside any repo. Errors count as seen so a broken
// state dir never spams the session.
func Seen(state, session, lang string) bool {
	if session == "" || strings.ContainsAny(session, "/\\") || strings.Contains(session, "..") {
		return true
	}
	if err := os.MkdirAll(state, 0o755); err != nil {
		return true
	}
	f := filepath.Join(state, session)
	b, _ := os.ReadFile(f)
	for _, l := range strings.Split(string(b), "\n") {
		if l == lang {
			return true
		}
	}
	h, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return true
	}
	defer h.Close()
	_, err = fmt.Fprintln(h, lang)
	return err != nil
}
