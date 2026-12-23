// Package home names what a home holds: things with settings and readings, the changes they accept, the contract of a
// driver, and the snapshot that every screen is made from. It does no input or output.
package home

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/saanuregh/hearth/internal/look"
)

// Settings is what can be set on a thing. A nil field is not named, or the thing does not have it.
type Settings struct {
	On    *bool  `json:"on,omitempty"`
	Level *int   `json:"level,omitempty"` // 1 to 100
	Color *Color `json:"color,omitempty"`
	Mode  *Mode  `json:"mode,omitempty"`
}

// Color is a white of a warmth, or a colour at full brightness.
type Color struct {
	White  bool     `json:"white,omitempty"`
	Warmth float64  `json:"warmth,omitempty"` // 0 warm to 1 cool
	RGB    look.RGB `json:"rgb"`
}

// Seen is the colour as a screen shows it.
func (c Color) Seen() look.RGB {
	if c.White {
		return look.White(c.Warmth)
	}
	return c.RGB
}

// Mode is a word the driver declares, such as "quiet". An empty mode is on, but in none of them.
type Mode string

// Skip is a step in the music.
type Skip string

// The steps in the music.
const (
	Next     Skip = "next"
	Previous Skip = "previous"
)

// TaskDone ticks or unticks a task.
type TaskDone struct {
	ID   string `json:"id"`
	Done bool   `json:"done"`
}

// Change is one command. Settings may be combined; every other field stands alone.
type Change struct {
	Settings
	Play    *bool     `json:"play,omitempty"`
	Skip    *Skip     `json:"skip,omitempty"`
	Seek    *int      `json:"seek,omitempty"` // seconds from the start
	Volume  *int      `json:"volume,omitempty"`
	Device  *string   `json:"device,omitempty"`
	Done    *TaskDone `json:"done,omitempty"`
	Add     *string   `json:"add,omitempty"`
	FadeOut *int      `json:"fadeOut,omitempty"` // minutes; 0 stops
}

// Empty reports whether no setting is named.
func (s Settings) Empty() bool { return s == Settings{} }

// Implied is the change with everything it implies: a level, colour or mode also switches on.
func (s Settings) Implied() Settings {
	if s.On == nil && (s.Level != nil || s.Color != nil || s.Mode != nil) {
		s.On = new(true)
	}
	return s
}

// Over lays the named settings of s over base.
func (s Settings) Over(base Settings) Settings {
	if s.On != nil {
		base.On = s.On
	}
	if s.Level != nil {
		base.Level = s.Level
	}
	if s.Color != nil {
		base.Color = s.Color
	}
	if s.Mode != nil {
		base.Mode = s.Mode
	}
	return base
}

// Class is what a thing is, so that no page guesses it from a reading.
type Class string

// The classes.
const (
	Light Class = "light"
	Plug  Class = "plug"
	Other Class = "other"
)

// Caps is what a thing can do.
type Caps struct {
	Class                          Class
	Switch, Dim, White, Color      bool
	Modes                          []Mode
	Readings                       []Quantity
	Media, Forecast, Agenda, Tasks bool
}

// Settable reports whether the thing has any setting.
func (c Caps) Settable() bool { return c.Switch || c.Dim || c.White || c.Color || len(c.Modes) > 0 }

// Device reports whether the thing stands somewhere in the home, unlike a service such as a calendar.
func (c Caps) Device() bool { return c.Class != Other || c.Settable() || len(c.Readings) > 0 }

// Or joins what two things can do, as a group does.
func (c Caps) Or(o Caps) Caps {
	c.Switch, c.Dim = c.Switch || o.Switch, c.Dim || o.Dim
	c.White, c.Color = c.White || o.White, c.Color || o.Color
	return c
}

// Keep drops the settings a thing does not have, for a member of a group.
func (c Caps) Keep(s Settings) Settings {
	if !c.Dim {
		s.Level = nil
	}
	if s.Color != nil && !c.takes(*s.Color) {
		s.Color = nil
	}
	return s
}

// A lamp with colours can make every white.
func (c Caps) takes(color Color) bool { return c.Color || color.White && c.White }

const (
	longestTask = 200
	longestFade = 24 * 60
)

// Check says why a thing with these abilities cannot take a change.
func (c Caps) Check(ch Change) error {
	parts := []struct {
		named bool
		check func() error
	}{
		{!ch.Settings.Empty(), func() error { return c.checkSettings(ch.Settings) }},
		{ch.Play != nil, c.needsMedia},
		{ch.Skip != nil, func() error {
			if *ch.Skip != Next && *ch.Skip != Previous {
				return fmt.Errorf("skip must be %q or %q, not %q", Next, Previous, *ch.Skip)
			}
			return c.needsMedia()
		}},
		{ch.Seek != nil, func() error {
			if *ch.Seek < 0 {
				return errors.New("seek must not be negative")
			}
			return c.needsMedia()
		}},
		{ch.Volume != nil, func() error {
			if *ch.Volume < 0 || *ch.Volume > 100 {
				return fmt.Errorf("volume must be 0 to 100, not %d", *ch.Volume)
			}
			return c.needsMedia()
		}},
		{ch.Device != nil, func() error {
			if *ch.Device == "" {
				return errors.New("device must be named")
			}
			return c.needsMedia()
		}},
		{ch.Done != nil, func() error {
			if ch.Done.ID == "" {
				return errors.New("the task must be named")
			}
			return c.needsTasks()
		}},
		{ch.Add != nil, func() error {
			if strings.TrimSpace(*ch.Add) == "" {
				return errors.New("a task needs a title")
			}
			if utf8.RuneCountInString(*ch.Add) > longestTask {
				return fmt.Errorf("a task's title may have at most %d characters", longestTask)
			}
			return c.needsTasks()
		}},
		{ch.FadeOut != nil, func() error {
			if c.Class != Light || !c.Dim {
				return errors.New("only a light that dims can fade out")
			}
			if *ch.FadeOut < 0 || *ch.FadeOut > longestFade {
				return fmt.Errorf("fade out must be 0 to %d minutes, not %d", longestFade, *ch.FadeOut)
			}
			return nil
		}},
	}
	var check func() error
	for _, p := range parts {
		if !p.named {
			continue
		}
		if check != nil {
			return errors.New("one command at a time")
		}
		check = p.check
	}
	if check == nil {
		return errors.New("nothing to change")
	}
	return check()
}

func (c Caps) needsMedia() error {
	if !c.Media {
		return errors.New("it does not play music")
	}
	return nil
}

func (c Caps) needsTasks() error {
	if !c.Tasks {
		return errors.New("it has no tasks")
	}
	return nil
}

func (c Caps) checkSettings(s Settings) error {
	if s.On != nil && !c.Switch {
		return errors.New("it cannot be switched")
	}
	if s.On != nil && !*s.On && (s.Level != nil || s.Color != nil || s.Mode != nil) {
		return errors.New("off cannot be combined with a level, colour or mode")
	}
	if s.Level != nil {
		if !c.Dim {
			return errors.New("it cannot be dimmed")
		}
		if *s.Level < 1 || *s.Level > 100 {
			return fmt.Errorf("level must be 1 to 100, not %d", *s.Level)
		}
	}
	if s.Color != nil {
		if s.Color.White && !(s.Color.Warmth >= 0 && s.Color.Warmth <= 1) {
			return fmt.Errorf("white must be 0, warm, to 1, cool, not %v", s.Color.Warmth)
		}
		if !c.takes(*s.Color) {
			if s.Color.White {
				return errors.New("it has no white")
			}
			return errors.New("it has no colours")
		}
	}
	if s.Mode != nil && !slices.Contains(c.Modes, *s.Mode) {
		if len(c.Modes) == 0 {
			return errors.New("it has no modes")
		}
		return fmt.Errorf("mode must be one of %q, not %q", c.Modes, *s.Mode)
	}
	return nil
}

// State is what a thing reported. Nil or empty is something the thing does not have.
type State struct {
	Settings
	Readings map[Quantity]float64
	Fault    string // in the driver's words, such as "filter door is open"; "" is none
	Media    *Media
	Forecast *Forecast
	Agenda   []Event
	Tasks    []Task
}

// Media is what a music service plays. Without a title nothing plays.
type Media struct {
	Playing              bool
	Title, Artist, Album string
	Art                  string // address of the picture
	Position, Length     int    // seconds, Position at At
	At                   time.Time
	Fixed                bool // the device takes no commands
	Volume               *int // nil where the device does not let others change it
	Devices              []MediaDevice
}

// MediaDevice is a place music can play.
type MediaDevice struct {
	ID, Name string
	Active   bool
}

// Forecast is the weather now and to come, in Celsius.
type Forecast struct {
	At          time.Time // when it was made
	Sky         look.Sky
	Word        string // more exact than the sky, such as "Snow"; "" for the usual word
	Temperature float64
	Hours       []Hour // from the current hour
	Days        []Day  // from today
}

// Hour is one hour of a forecast.
type Hour struct {
	At   time.Time
	Rain float64 // chance, 0 to 1
}

// Day is one day of a forecast.
type Day struct {
	Date      time.Time // midnight at home
	Low, High float64
	Rain      float64
}

// Event is one entry of a calendar.
type Event struct {
	Title      string
	Start, End time.Time // an all-day event runs from midnight to midnight at home
	AllDay     bool
}

// Task is one entry of a task list.
type Task struct {
	ID, Title string
	Due       time.Time // midnight at home; zero without a date
	Done      bool
}
