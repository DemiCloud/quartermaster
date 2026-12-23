// Package cred stores and resolves backend credentials.
//
// A credential is referenced from ladder.toml, never embedded:
//
//	store:NAME   a secret in the OS keyring (DPAPI, Secret Service) when the
//	             store has one, else in qm's own file (mode 0600)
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
	"runtime"
	"sort"
	"strings"
	"time"

	demibase "github.com/DemiCloud/DemiBase"
	"github.com/DemiCloud/DemiBase/secret"
)

const fileVersion = 1

// cmdTimeout bounds a cmd: reference.
const cmdTimeout = 15 * time.Second

// ringOpenTimeout bounds waiting for the OS keyring; hooks and delegation must not stall on a headless host.
const ringOpenTimeout = 2 * time.Second

// namesKey holds the index of keyring secrets, which cannot be listed. Names
// may not contain ':', so it cannot collide with one.
const namesKey = "qm:names"

// ring is the keyring surface Store needs; DemiBase's secret.Store satisfies it.
type ring interface {
	Get(key string) ([]byte, bool, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// Store is the secret store. With Keyring set, secrets live in an encrypted
// file under a key the OS holds, and the 0600 JSON file at Path is the
// fallback where no keyring is usable and the home of older secrets.
type Store struct {
	Path    string
	Keyring bool
	open    func(ctx context.Context) (ring, error) // test seam; nil means DemiBase secret
}

// ringPath is the encrypted file, beside Path.
func (s Store) ringPath() string {
	return filepath.Join(filepath.Dir(s.Path), "credentials.enc")
}

// ring returns the keyring, or nil when the store has none or none is usable.
func (s Store) ring() ring {
	if !s.Keyring {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), ringOpenTimeout)
	defer cancel()
	open := s.open
	if open == nil {
		open = func(ctx context.Context) (ring, error) {
			return secret.Open(ctx, "quartermaster", s.ringPath())
		}
	}
	r, err := open(ctx)
	if err != nil {
		return nil
	}
	return r
}

func ringNames(r ring) ([]string, error) {
	raw, ok, err := r.Get(namesKey)
	if err != nil || !ok {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil, errors.New("cred: keyring index is damaged")
	}
	return names, nil
}

func putRingNames(r ring, names []string) error {
	sort.Strings(names)
	raw, _ := json.Marshal(names)
	return r.Set(namesKey, raw)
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
	if looseMode(runtime.GOOS, info.Mode().Perm()) {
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

// looseMode reports whether perm lets group or others read the file. Windows
// has no Unix modes (Go reports 0666 or 0444), so it never refuses there.
func looseMode(goos string, perm os.FileMode) bool {
	return goos != "windows" && perm&0o077 != 0
}

// save writes the file atomically with mode 0600, creating the directory 0700.
func (s Store) save(d fileData) error {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	if err := demibase.WriteFile(s.Path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("cred: %w", err)
	}
	return nil
}

// Set stores value under name, replacing any existing secret.
func (s Store) Set(name, value string) error {
	_, err := s.SetWhere(name, value)
	return err
}

// SetWhere is Set that also says where the secret went: "keyring" or "file".
func (s Store) SetWhere(name, value string) (string, error) {
	if name == "" || strings.ContainsAny(name, " \t\n:") {
		return "", fmt.Errorf("cred: invalid name %q", name)
	}
	if value == "" {
		return "", errors.New("cred: empty secret")
	}
	if r := s.ring(); r != nil {
		names, err := ringNames(r)
		if err != nil {
			return "", fmt.Errorf("cred: keyring: %w", err)
		}
		if err := r.Set(name, []byte(value)); err != nil {
			return "", fmt.Errorf("cred: keyring: %w", err)
		}
		if !contains(names, name) {
			if err := putRingNames(r, append(names, name)); err != nil {
				return "", fmt.Errorf("cred: keyring: %w", err)
			}
		}
		// The keyring now holds it: drop any older plaintext copy.
		if d, err := s.load(); err == nil {
			if _, ok := d.Secrets[name]; ok {
				delete(d.Secrets, name)
				if err := s.save(d); err != nil {
					return "", err
				}
			}
		}
		return "keyring", nil
	}
	d, err := s.load()
	if err != nil {
		return "", err
	}
	d.Secrets[name] = value
	return "file", s.save(d)
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Get returns the secret stored under name.
func (s Store) Get(name string) (string, error) {
	if r := s.ring(); r != nil {
		if v, ok, err := r.Get(name); err == nil && ok {
			return string(v), nil
		}
	}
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
	found := false
	if r := s.ring(); r != nil {
		names, err := ringNames(r)
		if err != nil {
			return false, fmt.Errorf("cred: keyring: %w", err)
		}
		if contains(names, name) {
			found = true
			if err := r.Delete(name); err != nil {
				return false, fmt.Errorf("cred: keyring: %w", err)
			}
			rest := make([]string, 0, len(names))
			for _, n := range names {
				if n != name {
					rest = append(rest, n)
				}
			}
			if err := putRingNames(r, rest); err != nil {
				return false, fmt.Errorf("cred: keyring: %w", err)
			}
		}
	}
	d, err := s.load()
	if err != nil {
		return found, err
	}
	if _, ok := d.Secrets[name]; !ok {
		return found, nil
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
	if r := s.ring(); r != nil {
		rn, err := ringNames(r)
		if err != nil {
			return nil, fmt.Errorf("cred: keyring: %w", err)
		}
		for _, n := range rn {
			if !contains(out, n) {
				out = append(out, n)
			}
		}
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
