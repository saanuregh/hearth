// Command hearth is a small home hub: it talks to the devices and services named in its config and serves one web app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

const usage = `Usage: hearth <command>

  serve   run the hub and the web app
  check   check a config file without contacting anything
  probe   ask one device what it is and print its config
  do      switch or set something, for scripts: hearth do film
  history export what Hearth recorded, as CSV
  demo    run everything against simulated devices

"hearth <command> -h" explains one.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // so that a second signal ends it at once
	err := run(ctx, os.Args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
	case err != nil:
		fmt.Fprintln(os.Stderr, "hearth:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch command, args := args[0], args[1:]; command {
	case "serve":
		return serve(ctx, args, os.Stderr)
	case "check":
		return checkCommand(args, os.Stdout, os.Stderr)
	case "probe":
		return probe(ctx, args, os.Stdout)
	case "do":
		return do(ctx, args)
	case "history":
		return historyCommand(args, os.Stdout)
	case "demo":
		return demoCommand(ctx, args, os.Stdout, os.Stderr)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", command, usage)
	}
}

// newFlags makes the flags of one command, named by how to call it.
func newFlags(call string) *flag.FlagSet {
	f := flag.NewFlagSet(call, flag.ContinueOnError)
	f.SetOutput(io.Discard) // main prints the error, once
	return f
}

// parse reads flags that stand before, between or after the other arguments, and returns those.
func parse(f *flag.FlagSet, args []string) (others []string, err error) {
	for {
		err := f.Parse(args)
		if errors.Is(err, flag.ErrHelp) {
			f.SetOutput(os.Stdout)
			fmt.Printf("Usage: hearth %s\n\n", f.Name())
			f.PrintDefaults()
		}
		if err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			return others, nil
		}
		others, args = append(others, f.Arg(0)), f.Args()[1:]
	}
}

func misused(f *flag.FlagSet) error { return fmt.Errorf("usage: hearth %s", f.Name()) }
