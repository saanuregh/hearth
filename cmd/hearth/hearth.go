package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/hub"
	"github.com/saanuregh/hearth/internal/login"
	"github.com/saanuregh/hearth/internal/server"
)

// stopWithin is the time for the web server, the drivers and the sign-ins together, so that a stop takes less than five seconds.
const stopWithin = 4500 * time.Millisecond

// hearth is the hub, its sign-ins and its server, for `serve` and for the demo.
type hearth struct {
	hub    *hub.Hub
	logins *login.Logins
	server *server.Server
}

type parts struct {
	config    *config.Config                     // with its secrets
	state     string                             // a folder for the sign-ins and the history
	name      string                             // the host name it answers to on an address
	transport http.RoundTripper                  // to the online services; nil is the network
	signIns   func(*login.Logins) server.SignIns // nil uses them as they are
	log       *slog.Logger
}

// assemble puts Hearth together. It contacts nothing.
func assemble(p parts) (*hearth, error) {
	var h hearth
	var err error
	h.logins, err = login.New(filepath.Join(p.state, "logins.json"), appsOf(p.config), p.transport, p.log)
	if err != nil {
		return nil, err
	}
	clients := map[string]*http.Client{"": {Transport: p.transport}}
	for _, a := range h.logins.Accounts() {
		clients[a.ID] = h.logins.Client(a.ID)
	}
	h.hub, err = hub.New(hub.Options{
		Config: p.config, Clients: clients, Folder: p.state, Log: p.log,
	})
	if err != nil {
		return nil, err
	}
	h.logins.OnChange(h.hub.SetAccount)
	var signIns server.SignIns = h.logins
	if p.signIns != nil {
		signIns = p.signIns(h.logins)
	}
	h.server, err = server.New(server.Options{Hub: h.hub, SignIns: signIns, HTTP: clients[""], Name: p.name, Log: p.log})
	if err != nil {
		return nil, errors.Join(err, h.hub.Discard())
	}
	return &h, nil
}

// run answers on a listener until ctx ends, and closes it. When it returns, the history and the sign-ins are saved.
func (h *hearth) run(ctx context.Context, l net.Listener) error {
	for _, a := range h.logins.Accounts() {
		h.hub.SetAccount(a)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	patience, enough := context.WithCancel(context.Background())
	defer enough()
	context.AfterFunc(ctx, func() { time.AfterFunc(stopWithin, enough) })
	ended := make(chan error, 2)
	go func() { ended <- h.server.Run(ctx, l) }()
	go func() { ended <- h.hub.Run(ctx) }()
	var errs []error
	for len(errs) < 2 {
		select {
		case err := <-ended: // one without the other is no Hearth
			errs = append(errs, err)
			cancel()
		case <-patience.Done():
			// The hub saves before it waits for its drivers, so nothing is lost.
			return errors.Join(append(errs, errors.New("a connection did not end in time"))...)
		}
	}
	return errors.Join(append(errs, h.logins.Settle(patience))...)
}
