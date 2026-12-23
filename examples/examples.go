// Package examples holds whole configs to start from. The demo runs them.
package examples

import _ "embed"

// Home is home.toml.
//
//go:embed home.toml
var Home string

// Rooms is rooms.toml.
//
//go:embed rooms.toml
var Rooms string
