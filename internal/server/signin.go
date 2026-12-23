package server

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/saanuregh/hearth/internal/login"
)

// Nothing here logs an address: its query holds the code and the state of a sign-in.

func (s *Server) startSignIn(w http.ResponseWriter, r *http.Request) {
	account := r.PathValue("account")
	screen, _ := s.screenOf(r)
	back, err := cameFrom(r)
	if err != nil {
		s.toAccounts(w, r, screen, err)
		return
	}
	back.Path = "/login/" + account + "/callback"
	page, err := s.SignIns.Start(account, back.String(), screen)
	if err != nil {
		s.toAccounts(w, r, screen, err)
		return
	}
	redirect(w, http.StatusFound, page)
}

func (s *Server) finishSignIn(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	screen, found := s.SignIns.From(query.Get("state"))
	if !found && len(s.screens) > 1 {
		screen = anyScreen // the client chooses again, because another screen has another "Off"
	}
	s.toAccounts(w, r, screen, s.SignIns.Finish(r.Context(), r.PathValue("account"), query))
}

// toAccounts ends a sign-in on the page of the accounts, on the screen that it began on. What went wrong goes there in a cookie, because anyone can write
// an address with a sentence in it.
func (s *Server) toAccounts(w http.ResponseWriter, r *http.Request, screen string, err error) {
	if errors.Is(err, login.ErrNoAccount) {
		http.Error(w, "Hearth has no such account.", http.StatusNotFound)
		return
	}
	if err != nil {
		problem := "The sign-in did not work. Try again."
		if failure, ok := errors.AsType[*login.Failure](err); ok {
			problem = failure.Text
		} else {
			s.Log.Warn("sign-in failed", "account", r.PathValue("account"), "error", err)
		}
		at, unnamed := cameFrom(r)
		http.SetCookie(w, &http.Cookie{
			Name: "hearth-problem", Value: url.QueryEscape(problem), Path: "/", MaxAge: 60, SameSite: http.SameSiteStrictMode,
			Secure: unnamed != nil || at.Scheme == "https", // and not HttpOnly, because the app reads and deletes it
		})
	}
	redirect(w, http.StatusSeeOther, onScreen(screen, "page", "accounts"))
}

// onScreen is the address of the app on a screen, with what else it should do; "" is nothing.
func onScreen(screen, what, value string) string {
	query := url.Values{}
	if screen != "" {
		query.Set("screen", screen)
	}
	if what != "" {
		query.Set(what, value)
	}
	if len(query) == 0 {
		return "/"
	}
	return "/?" + query.Encode()
}

// redirect does what http.Redirect does without writing the address into a page as well.
func redirect(w http.ResponseWriter, status int, to string) {
	w.Header().Set("Location", to)
	w.WriteHeader(status)
}

// cameFrom is the address of Hearth as the browser knows it. Behind a proxy only the proxy knows the name.
func cameFrom(r *http.Request) (*url.URL, error) {
	host := r.Host
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		host, _, _ = strings.Cut(forwarded, ",")
		host = strings.TrimSpace(host)
	}
	at := &url.URL{Scheme: "https", Host: host}
	if loopback(at.Hostname()) {
		at.Scheme = "http"
	}
	if again, err := url.Parse(at.String()); err != nil || host == "" || again.Host != host {
		return nil, fmt.Errorf("%q is not a host name", host)
	}
	return at, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}
