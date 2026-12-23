package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

// ownSocket is where Hearth answers as a service.
const ownSocket = "/run/hearth/hearth.sock"

const answerWithin = 10 * time.Second

// do asks a running Hearth for one change, as a touch on a screen does.
func do(ctx context.Context, args []string) error {
	f := newFlags("do <thing, group, room or mood> [on | off | play | pause | <setting>=<value>]... [--at <socket or address>] [--confirmed]")
	at := f.String("at", ownSocket, "where Hearth answers: the path of its `socket`, or an address such as http://127.0.0.1:8480")
	confirmed := f.Bool("confirmed", false, "yes, also switch off a plug that asks first")
	words, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return misused(f)
	}
	change, err := changeOf(words[1:])
	if err != nil {
		return err
	}
	client, base, err := reach(*at)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	address := base + "/api/things/" + url.PathEscape(words[0])
	if *confirmed {
		address += "?confirmed=1"
	}
	return post(ctx, client, address, change)
}

// changeOf reads settings in the words of the config. Without any it switches on.
func changeOf(words []string) (c home.Change, err error) {
	if len(words) == 0 {
		words = []string{"on"}
	}
	seen := map[string]bool{}
	for _, word := range words {
		name, value, _ := strings.Cut(word, "=")
		slot := map[string]string{"off": "on", "white": "color", "pause": "play"}[name] // what cannot stand beside each other
		if slot == "" {
			slot = name
		}
		if seen[slot] {
			return c, fmt.Errorf("%q does not fit beside the words before it", word)
		}
		seen[slot] = true
		switch word {
		case "on", "off":
			c.On = new(word == "on")
			continue
		case "play", "pause":
			c.Play = new(word == "play")
			continue
		}
		switch name {
		case "level":
			c.Level, err = whole(value)
		case "volume":
			c.Volume, err = whole(value)
		case "fade":
			c.FadeOut, err = whole(value)
		case "mode":
			c.Mode = new(home.Mode(value))
		case "white":
			var warmth float64
			warmth, err = strconv.ParseFloat(value, 64)
			c.Color = &home.Color{White: true, Warmth: warmth}
		case "color":
			var rgb look.RGB
			rgb, err = look.ParseRGB(value)
			c.Color = &home.Color{RGB: rgb}
		default:
			err = errors.New("use on, off, play, pause, level=70, white=0.2, color=#ff8a62, mode=quiet, volume=40 or fade=30")
		}
		if err != nil {
			return c, fmt.Errorf("%q is no setting: %w", word, err)
		}
	}
	return c, nil
}

func whole(text string) (*int, error) {
	n, err := strconv.Atoi(text)
	return &n, err
}

// reach finds out how to speak to a Hearth on a socket or at an address.
func reach(at string) (client *http.Client, base string, err error) {
	if !strings.Contains(at, "://") {
		return over("unix", at), "http://localhost", nil
	}
	u, err := url.Parse(at)
	if err != nil {
		return nil, "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil, "", fmt.Errorf("%q is no address such as http://127.0.0.1:8480", at)
	}
	if u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return nil, "", fmt.Errorf("%q has more than a scheme, a name and a port", u.Redacted())
	}
	return &http.Client{}, (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), nil
}

// over speaks to one place, whatever name is asked for.
func over(network, address string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, address)
		},
	}}
}

func post(ctx context.Context, client *http.Client, address string, change home.Change) error {
	body, err := json.Marshal(change)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // it would lose the change
	a, err := client.Do(r)
	if err != nil {
		return fmt.Errorf("Hearth does not answer: %w", err)
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusAccepted {
		return nil
	}
	var refused struct{ Error string }
	text, err := io.ReadAll(io.LimitReader(a.Body, 1<<16))
	if err != nil {
		return fmt.Errorf("Hearth answers %s: %w", a.Status, err)
	}
	switch {
	case a.StatusCode == http.StatusMisdirectedRequest:
		return errors.New("Hearth does not answer to this name; use its IP address, or start it with --name and this name")
	case json.Unmarshal(text, &refused) != nil || refused.Error == "":
		return fmt.Errorf("Hearth answers %s", a.Status)
	case a.StatusCode == http.StatusPreconditionRequired:
		return fmt.Errorf("%s; add --confirmed if you are sure", refused.Error)
	}
	return errors.New(refused.Error)
}
