package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"syscall"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/miio"
	"github.com/saanuregh/hearth/internal/tuya"
)

// probe reads one device and prints the block for the config. It changes nothing.
func probe(ctx context.Context, args []string, out io.Writer) error {
	f := newFlags("probe <thing id> <address> [device id] --secrets <file> [--socket <path>] [--listen <address>]")
	secrets := f.String("secrets", "", "the secrets `file`, with the device's key under [keys] and the thing's id")
	socket := f.String("socket", ownSocket, "the `path` of the running Hearth's socket, which must not answer")
	listen := f.String("listen", "", "the `address` that Hearth listens on, if it uses no socket; it must not answer either")
	others, err := parse(f, args)
	switch {
	case err != nil:
		return err
	case len(others) < 2 || len(others) > 3 || *secrets == "":
		return misused(f)
	}
	if err := nobodyServes(ctx, "unix", *socket); err != nil {
		return err
	}
	if *listen != "" {
		if err := nobodyServes(ctx, "tcp", *listen); err != nil {
			return err
		}
	}
	id, address := others[0], others[1]
	key, err := keyOf(*secrets, id)
	if err != nil {
		return err
	}
	if len(others) == 3 {
		return probeTuya(ctx, out, id, address, others[2], key)
	}
	return probePurifier(ctx, out, id, address, key)
}

func probeTuya(ctx context.Context, out io.Writer, id, address, device, key string) error {
	r, err := tuya.Probe(ctx, address, device, key)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "It speaks version %s. Its data points:\n\n", r.Version)
	for _, p := range r.Points {
		fmt.Fprintf(out, "%5d  %s\n", p.ID, p.Value)
	}
	fmt.Fprintf(out, "\nFor the config:\n\n%s", r.Block(id))
	return nil
}

func probePurifier(ctx context.Context, out io.Writer, id, address, token string) error {
	r, err := miio.Probe(ctx, address, token)
	if r.Model != "" { // also when its properties could not be read
		fmt.Fprintf(out, "It is a %s with firmware %s.\n", r.Model, r.Firmware)
	}
	if err != nil {
		return err
	}
	fmt.Fprint(out, "Its properties:\n\n")
	for _, p := range r.Properties {
		fmt.Fprintf(out, "%3d.%-3d %-16s %v\n", p.Siid, p.Piid, p.Name, p.Value)
	}
	fmt.Fprintf(out, "\nFor the config:\n\n%s", r.Block(id))
	return nil
}

// nobodyServes makes sure that no Hearth holds the one connection a device takes.
func nobodyServes(ctx context.Context, network, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/health", nil)
	if err != nil {
		return err
	}
	a, err := over(network, address).Do(r)
	switch {
	case err == nil:
		a.Body.Close()
		return fmt.Errorf("Hearth runs and answers on %s; stop it first, because a device takes one connection at a time", address)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
		return nil
	}
	return fmt.Errorf("cannot tell whether Hearth runs: %w", err)
}

// keyOf reads one key without a config, because a device is probed before it is in one.
func keyOf(path, id string) (string, error) {
	var secrets struct{ Keys map[string]string }
	if _, err := config.DecodeSecrets(path, &secrets); err != nil {
		return "", err
	}
	key := secrets.Keys[id]
	if key == "" {
		return "", fmt.Errorf("%s: [keys] has no %s", path, id)
	}
	return key, nil
}
