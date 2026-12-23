package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/demicloud/quartermaster/internal/backend"
	"github.com/demicloud/quartermaster/internal/cred"
	"github.com/demicloud/quartermaster/internal/policy"
)

const authUsage = `qm auth - manage backend credentials
usage: qm auth set NAME | list | rm NAME | test BACKEND
`

// runAuth never prints a secret value. set reads the value from a no-echo
// prompt on a terminal, otherwise from the first line of stdin.
func runAuth(args []string, in io.Reader, out, errw io.Writer) int {
	store := cred.Store{Path: cred.DefaultPath(), Keyring: true}
	if len(args) == 0 {
		fmt.Fprint(errw, authUsage)
		return 2
	}
	switch {
	case args[0] == "set" && len(args) == 2:
		v, err := readSecret(in, errw, args[1])
		if err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		where, err := store.SetWhere(args[1], v)
		if err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		fmt.Fprintf(out, "stored %s in %s\n", args[1], where)
		return 0
	case args[0] == "rm" && len(args) == 2:
		ok, err := store.Delete(args[1])
		if err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		if !ok {
			fmt.Fprintf(errw, "qm: no stored secret %q\n", args[1])
			return 1
		}
		fmt.Fprintf(out, "removed %s\n", args[1])
		return 0
	case args[0] == "test" && len(args) == 2:
		return authTest(store, args[1], out, errw)
	case args[0] == "list" && len(args) == 1:
		return authList(store, out, errw)
	}
	fmt.Fprint(errw, authUsage)
	return 2
}

func readSecret(in io.Reader, errw io.Writer, name string) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(errw, "secret for %s: ", name)
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(errw)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no secret on stdin")
	}
	return strings.TrimSpace(line), nil
}

// authList shows stored names and, per backend, whether its references
// resolve. cmd: references are never run by list.
func authList(store cred.Store, out, errw io.Writer) int {
	names, err := store.Names()
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	fmt.Fprintf(out, "store %s: %d secret(s)\n", store.Path, len(names))
	for _, n := range names {
		fmt.Fprintf(out, "  %s\n", n)
	}
	p, err := policy.Load(policy.DefaultPath())
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	fmt.Fprintln(out, "backends:")
	for _, b := range p.Backends {
		for _, ref := range []string{b.Credential, b.Account} {
			if ref != "" {
				fmt.Fprintf(out, "  %-14s %-24s %s\n", b.Name, ref, refStatus(store, names, ref))
			}
		}
	}
	return 0
}

func refStatus(store cred.Store, names []string, ref string) string {
	scheme, arg, err := cred.Scheme(ref)
	if err != nil {
		return "invalid"
	}
	switch scheme {
	case "store":
		for _, n := range names {
			if n == arg {
				return "ok"
			}
		}
		return "missing"
	case "env":
		if os.Getenv(arg) != "" {
			return "ok"
		}
		return "missing"
	}
	return "not checked (cmd)"
}

// authTest sends a one-word prompt to the named backend to prove its
// credentials and URL work. Errors are redacted; secrets are never printed.
func authTest(store cred.Store, name string, out, errw io.Writer) int {
	p, err := policy.Load(policy.DefaultPath())
	if err != nil {
		fmt.Fprintln(errw, "qm:", err)
		return 1
	}
	var b *policy.Backend
	for i := range p.Backends {
		if p.Backends[i].Name == name {
			b = &p.Backends[i]
		}
	}
	if b == nil {
		fmt.Fprintf(errw, "qm: no backend %q in policy\n", name)
		return 1
	}
	if !backend.Supported(b.Class) {
		fmt.Fprintf(errw, "qm: class %s has no adapter yet\n", b.Class)
		return 1
	}
	spec := backend.Spec{Class: b.Class, URL: b.URL, Model: b.Model}
	var secrets []string
	for _, f := range []struct {
		ref string
		dst *string
	}{{b.Credential, &spec.Key}, {b.Account, &spec.Account}} {
		if f.ref == "" {
			continue
		}
		v, err := store.Resolve(f.ref)
		if err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		*f.dst = v
		secrets = append(secrets, v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := backend.Client{}.Chat(ctx, spec, "Reply with the single word OK.")
	if err != nil {
		fmt.Fprintln(errw, "qm:", cred.Redact(err.Error(), secrets...))
		return 1
	}
	fmt.Fprintf(out, "%s: ok (%.1fs, %d in, %d out)\n", name, res.Secs, res.Tin, res.Tout)
	return 0
}
