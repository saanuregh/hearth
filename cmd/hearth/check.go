package main

import (
	"fmt"
	"io"

	"github.com/saanuregh/hearth/internal/config"
)

func checkCommand(args []string, out, warnings io.Writer) error {
	f := newFlags("check <config file> [--secrets <file>]")
	secrets := f.String("secrets", "", "also check this secrets `file` against the config")
	files, err := parse(f, args)
	switch {
	case err != nil:
		return err
	case len(files) != 1:
		return misused(f)
	}
	if err := check(files[0], out, warnings); err != nil || *secrets == "" {
		return err
	}
	return checkSecrets(files[0], *secrets, out, warnings)
}

// check reads a config, contacts nothing, and prints the secrets it expects.
func check(path string, out, warnings io.Writer) error {
	c, err := config.Load(path, kinds)
	if err != nil {
		return err
	}
	for _, w := range c.Warnings {
		fmt.Fprintln(warnings, "warning:", w)
	}
	fmt.Fprintf(out, "%s is fine. Its secrets file needs:\n\n[keys]\n", path)
	for _, t := range c.Things {
		if t.Kind.Secret {
			fmt.Fprintf(out, "%s = \"...\"\n", t.ID)
		}
	}
	heading := "\n[accounts]\n"
	for _, a := range appsOf(c) {
		if a.NeedsSecret {
			fmt.Fprintf(out, "%s%s = \"...\"\n", heading, a.ID)
			heading = ""
		}
	}
	for _, s := range c.Screens[1:] {
		fmt.Fprintf(out, "\nThe screen %q is at /?screen=%s\n", s.Name, s.ID)
	}
	return nil
}

// checkSecrets names what a secrets file lacks. That is no mistake: the thing or account without its secret is marked,
// and everything else works.
func checkSecrets(path, secrets string, out, warnings io.Writer) error {
	c, err := config.Load(path, kinds)
	if err != nil {
		return err
	}
	if err := c.ReadSecrets(secrets); err != nil {
		return err
	}
	missing := 0
	lacks := func(table, id string) {
		missing++
		fmt.Fprintf(warnings, "warning: %s: [%s] has no %s\n", secrets, table, id)
	}
	for _, t := range c.Things {
		if t.Kind.Secret && t.Key == "" {
			lacks("keys", t.ID)
		}
	}
	for _, a := range appsOf(c) {
		if a.NeedsSecret && a.Secret == "" {
			lacks("accounts", a.ID)
		}
	}
	if missing == 0 {
		fmt.Fprintf(out, "\n%s has all of them.\n", secrets)
	}
	return nil
}
