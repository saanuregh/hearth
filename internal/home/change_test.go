package home

import (
	"strings"
	"testing"
)

func TestCapsRejectWrongChange(t *testing.T) {
	lamp := Caps{Class: Light, Switch: true, Dim: true, White: true}
	strip := Caps{Class: Light, Switch: true, Dim: true, Color: true}
	plug := Caps{Class: Plug, Switch: true}
	purifier := Caps{Class: Other, Switch: true, Modes: []Mode{"quiet", "auto"}}
	music := Caps{Class: Other, Media: true}
	tasks := Caps{Class: Other, Tasks: true}
	level := func(n int) Change { return Change{Settings: Settings{Level: new(n)}} }
	color := func(c Color) Change { return Change{Settings: Settings{Color: &c}} }

	for name, c := range map[string]struct {
		caps   Caps
		change Change
		want   string // "" is accepted
	}{
		"nothing":               {lamp, Change{}, "nothing to change"},
		"level":                 {lamp, level(45), ""},
		"level zero":            {lamp, level(0), "1 to 100"},
		"level too high":        {lamp, level(101), "1 to 100"},
		"level of a plug":       {plug, level(45), "cannot be dimmed"},
		"off with a level":      {lamp, Change{Settings: Settings{On: new(false), Level: new(4)}}, "off cannot be combined"},
		"on with a level":       {lamp, Change{Settings: Settings{On: new(true), Level: new(4)}}, ""},
		"white":                 {lamp, color(Color{White: true, Warmth: 0.5}), ""},
		"white outside":         {lamp, color(Color{White: true, Warmth: 1.5}), "0, warm, to 1, cool"},
		"white on a colour one": {strip, color(Color{White: true}), ""},
		"colour on a white one": {lamp, color(Color{}), "no colours"},
		"mode":                  {purifier, Change{Settings: Settings{Mode: new(Mode("quiet"))}}, ""},
		"unknown mode":          {purifier, Change{Settings: Settings{Mode: new(Mode("turbo"))}}, "must be one of"},
		"mode of a lamp":        {lamp, Change{Settings: Settings{Mode: new(Mode("quiet"))}}, "no modes"},
		"switch the music":      {music, Change{Settings: Settings{On: new(true)}}, "cannot be switched"},
		"pause":                 {music, Change{Play: new(false)}, ""},
		"pause a lamp":          {lamp, Change{Play: new(false)}, "does not play music"},
		"skip sideways":         {music, Change{Skip: new(Skip("up"))}, "skip must be"},
		"seek backwards":        {music, Change{Seek: new(-1)}, "negative"},
		"volume":                {music, Change{Volume: new(101)}, "0 to 100"},
		"two commands":          {music, Change{Play: new(true), Volume: new(4)}, "one command at a time"},
		"tick":                  {tasks, Change{Done: &TaskDone{ID: "a", Done: true}}, ""},
		"tick nothing":          {tasks, Change{Done: &TaskDone{}}, "must be named"},
		"add":                   {tasks, Change{Add: new("Milk")}, ""},
		"add nothing":           {tasks, Change{Add: new("  ")}, "needs a title"},
		"add a book":            {tasks, Change{Add: new(strings.Repeat("a", 201))}, "at most 200"},
		"add to a lamp":         {lamp, Change{Add: new("Milk")}, "no tasks"},
		"fade":                  {lamp, Change{FadeOut: new(30)}, ""},
		"fade a plug":           {plug, Change{FadeOut: new(30)}, "only a light"},
		"fade backwards":        {lamp, Change{FadeOut: new(-1)}, "fade out must be"},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.caps.Check(c.change)
			if c.want == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}
