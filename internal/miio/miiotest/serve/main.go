//go:build ignore

// Serve runs the fake purifier on the UDP address it is given, or on any free port of 127.0.0.1, and prints the port, for
// nix/checks/miio.py. It ends when its standard input closes, so it never outlives the check. Build it by naming this file: the build tag keeps a tool
// that only a check needs out of ./...
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/saanuregh/hearth/internal/miio/miiotest"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	address := "127.0.0.1:0"
	if len(os.Args) > 1 {
		address = os.Args[1]
	}
	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		return fmt.Errorf("open a port: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		io.Copy(io.Discard, os.Stdin)
		cancel()
	}()
	fmt.Println(conn.LocalAddr().(*net.UDPAddr).Port)
	return miiotest.New(miiotest.Options{}).Serve(ctx, conn)
}
