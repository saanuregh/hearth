package main

import (
	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/google"
	"github.com/saanuregh/hearth/internal/login"
	"github.com/saanuregh/hearth/internal/spotify"
)

// providers lists every sign-in. A service with a new one needs one line here.
var providers = []login.Provider{
	google.SignIn,
	spotify.SignIn,
}

// appsOf joins the providers with the client ids and secrets of the accounts that the config names.
func appsOf(c *config.Config) (apps []login.App) {
	for _, p := range providers {
		if client, named := c.Accounts[p.ID]; named {
			apps = append(apps, login.App{Provider: p, ClientID: client.ID, Secret: client.Secret})
		}
	}
	return apps
}
