package home

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Snapshot is everything the screens are made from, at one moment. Nobody changes it after it was published.
type Snapshot struct {
	Run    string // random for each start of the hub
	Rev    uint64 // grows with each change
	House  House
	Things []Thing // by id
	Rooms  []Room  // by name
	Fades  map[string]Fade
	// Screens begins with the one of a client that names none.
	Screens []Screen
	Sources []Source // what is recorded, for the graphs of all screens

	Energy   Energy
	Unsaved  bool      // the history cannot be written
	Accounts []Account // by id
}

// House is the home's place and habits.
type House struct {
	Place
	Clock24, Monday, Fahrenheit bool
}

// Condition is how a thing's connection stands.
type Condition int

// The conditions.
const (
	Connecting Condition = iota
	Ready
	Silent
)

// Problem is why a thing cannot work until the owner does something.
type Problem int

// The problems.
const (
	NoProblem Problem = iota
	NoKey
	WrongKey
)

// Thing is one device or service.
type Thing struct {
	ID, Name string
	Kind     Kind
	Caps     Caps
	Room     string // its id; "" is no room
	Confirm  string // what cutting its power means; "" asks nothing
	Locked   string // why nobody may switch it; "" is not locked

	Condition Condition
	Since     time.Time // of the condition
	Problem   Problem
	Known     bool     // it answered at least once since the hub started
	State     State    // the last it reported
	Asked     Settings // not confirmed yet
	AskedAt   time.Time
	FailedAt  time.Time // of the last command that failed; zero is none
	Alarms    []Quantity

	Private bool // the history leaves it out
}

// Shown is what a screen shows: what was asked, else what is true.
func (t *Thing) Shown() Settings { return t.Asked.Over(t.State.Settings) }

// On reports whether the thing is shown as on.
func (t *Thing) On() bool { on := t.Shown().On; return on != nil && *on }

// Fade is a row on its way to off.
type Fade struct {
	Minutes int
	Ends    time.Time
}

// Room is a place in the home. It says where things are, not what a screen shows.
type Room struct{ ID, Name, Icon string }

// Screen is the home's own choice of what stands where on some of its clients.
type Screen struct {
	ID, Name   string // ID "" is the screen of a client that names none
	Room       string // the only one that "Off" darkens; "" is the whole home
	Rows       []Row
	Moods      []Mood
	Numbers    []Source
	Graphs     []Source
	Plugs      []string // every plug
	Music      string   // the id of the player; "" is none
	Time       bool     // it stands large, in place of the temperature outside
	Kiosk      bool     // nobody closes this screen
	NoCalendar bool     // events and tasks stay away
}

// Icons reports whether the rows show their icons in place of their names. Three lamps side by side are too narrow for most
// names, and a mix of both looks uneven.
func (s *Screen) Icons() bool {
	return len(s.Rows) == 3 && !slices.ContainsFunc(s.Rows, func(r Row) bool { return r.Icon == "" })
}

// Row is one lamp, group or switch on the first screen.
type Row struct {
	ID, Name, Icon string
	Group          bool
	Things         []string
}

// Mood is a set of settings for several things. Every lamp it does not name goes off.
type Mood struct {
	ID, Name string
	Room     string // the only one it touches; "" is the whole home
	Sets     map[string]Settings
}

// Wants is what a mood sets on a thing. It is not touched when the second result is false.
func (m *Mood) Wants(t *Thing) (Settings, bool) {
	if set, named := m.Sets[t.ID]; named {
		return set.Implied(), true
	}
	return Settings{On: new(false)}, t.Caps.Class == Light && (m.Room == "" || m.Room == t.Room)
}

// Source is where a number comes from. Without a thing it is the sum over all plugs.
type Source struct {
	Thing    string
	Quantity Quantity
}

// Account is a sign-in to a service.
type Account struct {
	ID, Title      string
	SignedIn, Ever bool
	Ends           time.Time // when the sign-in ends by itself; zero is never
}

// Energy is what the plugs used, in kilowatt hours.
type Energy struct {
	Today, Month Usage
	Since        time.Time // when the history began; zero is not yet
}

// Usage is the energy of a span.
type Usage struct {
	Plugs map[string]float64
	Gap   bool // some of it was missed
}

// With adds what a plug used. The usage it is called on stays as it is.
func (u Usage) With(plug string, kilowattHours float64) Usage {
	if u.Plugs = maps.Clone(u.Plugs); u.Plugs == nil {
		u.Plugs = map[string]float64{}
	}
	u.Plugs[plug] += kilowattHours
	return u
}

// Total is the energy of all plugs.
func (u Usage) Total() float64 {
	sum := 0.0
	for _, v := range u.Plugs {
		sum += v
	}
	return sum
}

// History is the last 24 hours of the graphs, one point a minute, the newest last; nil is a gap.
type History struct {
	Until time.Time
	Since time.Time // of the first point
	Lines [][]*float64
}

// Thing finds a thing by its id; nil when there is none.
func (s *Snapshot) Thing(id string) *Thing {
	i, ok := slices.BinarySearchFunc(s.Things, id, func(t Thing, id string) int { return strings.Compare(t.ID, id) })
	if !ok {
		return nil
	}
	return &s.Things[i]
}

// Called is the name of a thing where another one has the same name. Without a room it stays as it is.
func Called(room, name string) string {
	if room == "" {
		return name
	}
	return room + ": " + name
}
