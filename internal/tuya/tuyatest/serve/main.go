// Command serve runs one fake Tuya lamp for each version of the protocol on 127.0.0.1, for nix/checks/tuya.py. It prints
// a line of JSON with their ports and stops when its input ends, so it never outlives the check.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/saanuregh/hearth/internal/tuya/tuyatest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

type served struct {
	Version string `json:"version"`
	Listed  bool   `json:"listed"`
	Port    int    `json:"port"`
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: serve <key of 16 characters>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(key string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lamps []served
	for _, lamp := range []served{{Version: wire.V33}, {Version: wire.V34}, {Version: wire.V35}, {Version: wire.V33, Listed: true}, {Version: wire.V34, Listed: true}} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		lamp.Port = l.Addr().(*net.TCPAddr).Port
		lamps = append(lamps, lamp)
		fake := tuyatest.New(tuyatest.Options{Version: lamp.Version, Key: key, Listed: lamp.Listed, Points: wire.Points{
			20: wire.Of(false), 21: wire.Of("white"), 22: wire.Of(500), 23: wire.Of(0), 24: wire.Of("000003e803e8"),
		}})
		go fake.Serve(ctx, l)
	}
	if err := json.NewEncoder(os.Stdout).Encode(lamps); err != nil {
		return err
	}
	_, err := io.Copy(io.Discard, os.Stdin)
	return err
}
