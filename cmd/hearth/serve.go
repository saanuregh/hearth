package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/saanuregh/hearth/internal/config"
)

func serve(ctx context.Context, args []string, stderr io.Writer) error {
	f := newFlags("serve --config <file> [--secrets <file>] [--state <folder>] (--socket <path> | --listen <address> [--name <host>])")
	file := f.String("config", "", "the config `file`")
	secrets := f.String("secrets", "", "the secrets `file`; a thing without its key is marked, and the rest works")
	state := f.String("state", "/var/lib/hearth", "the `folder` for the sign-ins and the history")
	socket := f.String("socket", "", "answer on a Unix socket at this `path`")
	address := f.String("listen", "", "answer on this `address`, such as 127.0.0.1:8480")
	name := f.String("name", "", "with --listen, also answer to this `host` name, such as the one of a proxy in front")
	others, err := parse(f, args)
	switch {
	case err != nil:
		return err
	case len(others) > 0 || *file == "" || (*socket == "") == (*address == "") || *name != "" && *address == "":
		return misused(f)
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	h, l, err := prepare(ctx, *file, *secrets, *state, *socket, *address, *name, log)
	if err != nil {
		return oneLine{err}
	}
	log.Info("Hearth answers", "at", l.Addr().String())
	if err := h.run(ctx, l); err != nil {
		return oneLine{err}
	}
	log.Info("Hearth stopped")
	return nil
}

// prepare does everything that can fail at a start. The listener comes last, so that whoever waits for it finds a home.
func prepare(ctx context.Context, file, secrets, state, socket, address, name string, log *slog.Logger) (*hearth, net.Listener, error) {
	c, err := config.Load(file, kinds)
	if err != nil {
		return nil, nil, err
	}
	for _, w := range c.Warnings {
		log.Warn(w)
	}
	if secrets != "" {
		if err := c.ReadSecrets(secrets); err != nil {
			return nil, nil, err
		}
	}
	// It holds tokens, so nobody else may look in.
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, nil, fmt.Errorf("the state folder: %w", err)
	}
	h, err := assemble(parts{config: c, state: state, name: name, log: log})
	if err != nil {
		return nil, nil, err
	}
	var l net.Listener
	if socket != "" {
		l, err = listenSocket(ctx, socket)
	} else {
		l, err = new(net.ListenConfig).Listen(ctx, "tcp", address)
	}
	if err != nil {
		return nil, nil, errors.Join(err, h.hub.Discard())
	}
	return h, l, nil
}

// oneLine shows an error as one line, because each line is an entry of its own in a system's log.
type oneLine struct{ error }

func (o oneLine) Unwrap() error { return o.error }

func (o oneLine) Error() string {
	var text strings.Builder
	for line := range strings.Lines(o.error.Error()) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch before := text.String(); {
		case before == "":
		case strings.HasSuffix(before, ":"):
			text.WriteString(" ")
		default:
			text.WriteString("; ")
		}
		text.WriteString(line)
	}
	return text.String()
}

// listenSocket opens a socket for its owner and group, such as a proxy's.
func listenSocket(ctx context.Context, path string) (net.Listener, error) {
	if err := removeStale(ctx, path); err != nil {
		return nil, err
	}
	l, err := new(net.ListenConfig).Listen(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// removeStale removes the socket of a Hearth that was killed. One that still answers keeps it.
func removeStale(ctx context.Context, path string) error {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode().Type() != fs.ModeSocket:
		return fmt.Errorf("%s is in the way: it is not a socket", path)
	}
	c, err := new(net.Dialer).DialContext(ctx, "unix", path)
	switch {
	case err == nil:
		c.Close()
		return fmt.Errorf("%s: another program answers on it", path)
	case errors.Is(err, syscall.ECONNREFUSED):
		return os.Remove(path)
	}
	return fmt.Errorf("the old socket: %w", err)
}
