// Package logintest signs in to a fake service, for the tests of whatever needs an account.
package logintest

import (
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/saanuregh/hearth/internal/login"
)

// Redirect is where the invented Hearth takes a browser back.
const Redirect = "https://hearth.example.com/login/callback"

// New makes the sign-ins of one provider, in a file of the test, with nobody signed in.
func New(t testing.TB, provider login.Provider, service http.RoundTripper) *login.Logins {
	t.Helper()
	app := login.App{Provider: provider, ClientID: "client-id", Secret: "client-secret"}
	l, err := login.New(filepath.Join(t.TempDir(), "logins.json"), []login.App{app}, service, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// SignIn makes a signed client. Approve plays the owner on the service's page, as fake.Services does.
func SignIn(t testing.TB, provider login.Provider, service http.RoundTripper, approve func(string) (url.Values, error)) *http.Client {
	t.Helper()
	l := New(t, provider, service)
	address, err := l.Start(provider.ID, Redirect, "")
	if err != nil {
		t.Fatal(err)
	}
	query, err := approve(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Finish(t.Context(), provider.ID, query); err != nil {
		t.Fatal(err)
	}
	return l.Client(provider.ID)
}
