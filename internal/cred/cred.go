// Package cred stores and resolves backend credentials.
//
// A credential is referenced from ladder.toml, never embedded:
//
//	store:NAME   a secret in qm's own file (mode 0600)
//	env:NAME     an environment variable
//	cmd:COMMAND  stdout of a command (run without a shell)
//
// Values are never included in error messages.
package cred

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const fileVersion = 1

// cmdTimeout bounds a cmd: reference.
const cmdTimeout = 15 * time.Second

// Store is the on-disk secret store: a JSON file readable only by its owner.
type Store struct {
	Path string
}

type fileData struct {
	Version int               `json:"version"`
	Secrets map[string]string `json:"secrets"`
}

// DefaultPath returns $QM_CREDENTIALS, else
// $XDG_STATE_HOME/quartermaster/credentials.json, else
// ~/.local/state/quartermaster/credentials.json.
func DefaultPath() string {
	if v := os.Getenv("QM_CREDENTIALS"); v != "" {
		return v
	}
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "quartermaster", "credentials.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".local", "state", "quartermaster", "credentials.json")
	}
	return filepath.Join(home, ".local", "state", "quartermaster", "credentials.json")
}

// load reads the file. A missing file is an empty store. A file readable by
// group or others is refused.
func (s Store) load() (fileData, error) {
	d := fileData{Version: fileVersion, Secrets: map[string]string{}}
	info, err := os.Stat(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, fmt.Errorf("cred: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return d, fmt.Errorf("cred: %s has mode %04o; run chmod 600 on it", s.Path, info.Mode().Perm())
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		return d, fmt.Errorf("cred: %w", err)
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return fileData{}, fmt.Errorf("cred: %s: not valid JSON", s.Path)
	}
	if d.Version != fileVersion {
		return fileData{}, fmt.Errorf("cred: %s: unsupported version %d", s.Path, d.Version)
	}
	if d.Secrets == nil {
		d.Secrets = map[string]string{}
	}
	return d, nil
}

// save writes the file atomically with mode 0600, creating the directory 0700.
func (s Store) save(d fileData) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("cred: %w", err)
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("cred: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.Path); err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	return nil
}

// Set stores value under name, replacing any existing secret.
func (s Store) Set(name, value string) error {
	if name == "" || strings.ContainsAny(name, " \t\n:") {
		return fmt.Errorf("cred: invalid name %q", name)
	}
	if value == "" {
		return errors.New("cred: empty secret")
	}
	d, err := s.load()
	if err != nil {
		return err
	}
	d.Secrets[name] = value
	return s.save(d)
}

// Get returns the secret stored under name.
func (s Store) Get(name string) (string, error) {
	d, err := s.load()
	if err != nil {
		return "", err
	}
	v, ok := d.Secrets[name]
	if !ok {
		return "", fmt.Errorf("cred: no stored secret %q", name)
	}
	return v, nil
}

// Delete removes name. It reports whether the name existed.
func (s Store) Delete(name string) (bool, error) {
	d, err := s.load()
	if err != nil {
		return false, err
	}
	if _, ok := d.Secrets[name]; !ok {
		return false, nil
	}
	delete(d.Secrets, name)
	return true, s.save(d)
}

// Names returns the stored secret names, sorted. Values are never returned.
func (s Store) Names() ([]string, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(d.Secrets))
	for n := range d.Secrets {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// Scheme splits a reference into its scheme and argument.
func Scheme(ref string) (scheme, arg string, err error) {
	scheme, arg, ok := strings.Cut(ref, ":")
	if !ok || arg == "" {
		return "", "", fmt.Errorf("cred: reference %q must look like store:NAME, env:NAME or cmd:COMMAND", ref)
	}
	switch scheme {
	case "store", "env", "cmd":
		return scheme, arg, nil
	}
	return "", "", fmt.Errorf("cred: unknown scheme %q in reference (want store, env or cmd)", scheme)
}

// Resolve returns the secret a reference points at.
func (s Store) Resolve(ref string) (string, error) {
	scheme, arg, err := Scheme(ref)
	if err != nil {
		return "", err
	}
	switch scheme {
	case "store":
		return s.Get(arg)
	case "env":
		v := os.Getenv(arg)
		if v == "" {
			return "", fmt.Errorf("cred: environment variable %s is empty or unset", arg)
		}
		return v, nil
	default:
		return runCmd(arg)
	}
}

// runCmd runs a command without a shell and returns trimmed stdout.
func runCmd(command string) (string, error) {
	argv := strings.Fields(command)
	if len(argv) == 0 {
		return "", errors.New("cred: empty cmd reference")
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	var out bytes.Buffer
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Stdout = &out
	if err := c.Run(); err != nil {
		// stderr and stdout are deliberately not echoed: either may hold a secret.
		return "", fmt.Errorf("cred: command %q failed", argv[0])
	}
	v := strings.TrimRight(out.String(), "\r\n")
	if v == "" {
		return "", fmt.Errorf("cred: command %q printed nothing", argv[0])
	}
	return v, nil
}

// Redact replaces every non-empty secret in text with "***".
func Redact(text string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "***")
		}
	}
	return text
}
