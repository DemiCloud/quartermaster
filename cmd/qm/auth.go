package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/demicloud/quartermaster/internal/cred"
	"github.com/demicloud/quartermaster/internal/policy"
)

const authUsage = `qm auth - manage backend credentials
usage: qm auth set NAME | list | rm NAME
`

// runAuth never prints a secret value. set reads the value from a no-echo
// prompt on a terminal, otherwise from the first line of stdin.
func runAuth(args []string, in io.Reader, out, errw io.Writer) int {
	store := cred.Store{Path: cred.DefaultPath()}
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
		if err := store.Set(args[1], v); err != nil {
			fmt.Fprintln(errw, "qm:", err)
			return 1
		}
		fmt.Fprintf(out, "stored %s\n", args[1])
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
