package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/history"
)

// historyCommand prints what was recorded. It only reads, so Hearth may run beside it.
func historyCommand(args []string, out io.Writer) error {
	f := newFlags("history export [--state <folder>] [--from <day>] [--to <day>] [<thing> | <thing>.<fact>]...")
	state := f.String("state", "/var/lib/hearth", "the `folder` that Hearth keeps it in")
	from := f.String("from", "", "the first `day`, such as 2026-12-23")
	to := f.String("to", "", "the last `day`")
	names, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(names) == 0 || names[0] != "export" {
		return misused(f)
	}
	names = names[1:]
	for _, day := range []string{*from, *to} {
		if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
			return fmt.Errorf("a day looks like 2026-12-23, not %q", day)
		}
	}
	s, err := history.Read(*state)
	if err != nil {
		return err
	}
	w := csv.NewWriter(out)
	if err := w.Write([]string{"time", "name", "value"}); err != nil {
		return err
	}
	err = s.Export(*from, *to, func(name string) bool {
		thing, _, _ := strings.Cut(name, ".")
		return len(names) == 0 || slices.Contains(names, name) || slices.Contains(names, thing)
	}, w.Write)
	if w.Flush(); err == nil {
		err = w.Error()
	}
	return err
}
