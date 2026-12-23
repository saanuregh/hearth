// Package view turns a snapshot of the home into what the screens show. Every word on a screen is chosen here, except
// the few that only a client can know, such as "No connection".
package view

import "time"

// View is everything the screens show. Whatever sends a command carries its thing's id, so no client knows a thing by name.
type View struct {
	Run   string `json:"run"`   // random for each start of the hub
	Rev   uint64 `json:"rev"`   // grows within one run
	Build string `json:"build"` // of the web app the server holds

	Now     time.Time            `json:"now"`              // clients count on from here
	Offset  int                  `json:"offset"`           // of the home's clock from UTC, in seconds
	Monday  bool                 `json:"monday,omitempty"` // the week starts on it
	Night   bool                 `json:"night,omitempty"`
	Clock24 bool                 `json:"clock24,omitempty"`
	Time    bool                 `json:"time,omitempty"`  // it stands large, in place of the temperature outside
	Kiosk   bool                 `json:"kiosk,omitempty"` // nobody closes this screen
	Sky     *Sky                 `json:"sky,omitempty"`   // nil without a forecast
	Lines   [3]*Line             `json:"lines"`
	Numbers []Number             `json:"numbers,omitempty"`
	Music   *Music               `json:"music,omitempty"` // nil when the home has no player
	Rows    []Row                `json:"rows,omitempty"`
	Moods   []Mood               `json:"moods,omitempty"`
	Off     *Mood                `json:"off,omitempty"`   // nil when there is nothing to switch off
	Light   map[string]LightPage `json:"light,omitempty"` // by row, and by lamp for those in no row
	Devices []Place              `json:"devices,omitempty"`
	Room    Room                 `json:"room"`
	Power   Power                `json:"power"`
	Day     Day                  `json:"day"`
	Weather Weather              `json:"weather"`
	Trouble []Line               `json:"trouble,omitempty"`

	Accounts []Account `json:"accounts,omitempty"`

	Screens []ScreenLink `json:"screens,omitempty"` // when there are several
	Choose  bool         `json:"choose,omitempty"`  // the client asked for a screen that there is not
}

// ScreenLink is one of the screens a client can show. ID "" is the one of a client that names none.
type ScreenLink struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on,omitempty"` // it is this one
}

// Opens is the page a touch leads to; "" is none. The page of a row is "light/" and its id, the chart of a fact "chart/" and
// its name.
type Opens string

// The pages.
const (
	OpensPower    Opens = "power"
	OpensRoom     Opens = "room"
	OpensDay      Opens = "day"
	OpensWeather  Opens = "weather"
	OpensMusic    Opens = "music"
	OpensTrouble  Opens = "trouble"
	OpensAccounts Opens = "accounts"
	OpensDevices  Opens = "devices"
	OpensScreens  Opens = "screens"
	OpensLight    Opens = "light/"
	OpensChart    Opens = "chart/"
)

// Sky is the weather now.
type Sky struct {
	Kind   string  `json:"kind"` // a look.Sky
	Moon   float64 `json:"moon"` // its lit part
	Waning bool    `json:"waning,omitempty"`
	Temp   string  `json:"temp"`
	Word   string  `json:"word"`
}

// Line is one of the three lines, or one trouble. End is never cut; Right may be.
type Line struct {
	Left    string `json:"left"`
	Right   string `json:"right"`
	End     string `json:"end,omitempty"`
	Trouble bool   `json:"trouble,omitempty"`
	Hint    string `json:"hint,omitempty"` // what the list of troubles says about it
	Opens   Opens  `json:"opens,omitempty"`
}

// Number is one large figure.
type Number struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Name  string `json:"name"` // the label of an unknown value
	Alarm bool   `json:"alarm,omitempty"`
	Opens Opens  `json:"opens,omitempty"`
}

// Row is one lamp, or a thing that only switches.
type Row struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Icon    string `json:"icon,omitempty"` // in place of the name, of look.Icons
	Text    string `json:"text"`           // "45%", "Off"
	Note    string `json:"note,omitempty"` // "off 8:12", "1 of 2", "setting"
	Warn    string `json:"warn,omitempty"` // "Still 45%", "No answer"
	Dims    bool   `json:"dims,omitempty"` // else it only switches
	On      bool   `json:"on,omitempty"`
	Dead    bool   `json:"dead,omitempty"`    // it does not answer
	Confirm bool   `json:"confirm,omitempty"` // switching it off asks on the Power page
	Level   int    `json:"level,omitempty"`   // the last one while it is off
	Glow    []Glow `json:"glow,omitempty"`
	Opens   Opens  `json:"opens,omitempty"`
}

// Glow is the light of one lamp, in the order from the foot upwards.
type Glow struct {
	Color string `json:"color"`
	Share int    `json:"share"`
}

// Mood is a small copy of the lamps as they will be.
type Mood struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	On    bool       `json:"on,omitempty"`
	Off   bool       `json:"off,omitempty"`   // a touch switches its id off, not on
	Lamps []MoodLamp `json:"lamps,omitempty"` // one per row that dims
}

// MoodLamp is a lamp in a mood; level 0 is off.
type MoodLamp struct {
	Level int    `json:"level,omitempty"`
	Glow  []Glow `json:"glow,omitempty"`
}

// Notice stands in place of a page's content.
type Notice struct {
	Title   string `json:"title"`
	Text    string `json:"text"`
	Account string `json:"account,omitempty"` // whose sign-in ends it
}

// LightPage is the page of one row, or of a lamp in no row.
type LightPage struct {
	Name        string   `json:"name"`
	Alone       bool     `json:"alone,omitempty"` // no row of the first screen shows it
	Lamps       []Row    `json:"lamps"`
	Pins        []Pin    `json:"pins,omitempty"`
	Field       []string `json:"field,omitempty"` // the lamps that take a colour
	Strip       []string `json:"strip,omitempty"` // the lamps that take a white
	History     Opens    `json:"history,omitempty"`
	FadeOff     string   `json:"fadeOff,omitempty"`
	FadeMinutes int      `json:"fadeMinutes,omitempty"`
	Notice      *Notice  `json:"notice,omitempty"`
}

// Pin is the place of a lamp's colour on the field or the strip, 0 to 1.
type Pin struct {
	ID     string  `json:"id"`
	Letter string  `json:"letter"`
	Color  string  `json:"color"`
	White  bool    `json:"white,omitempty"`
	X      float64 `json:"x"`
	Y      float64 `json:"y,omitempty"`
}

// Place is one room with its devices. Without a name it is the only one.
type Place struct {
	Name   string  `json:"name,omitempty"`
	Icon   string  `json:"icon,omitempty"` // of look.Icons
	Things []Thing `json:"things"`
}

// Thing is one line of the page of all devices.
type Thing struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Text    string `json:"text"`             // "45%", "154 W", "No answer"
	Fault   bool   `json:"fault,omitempty"`  // Text is trouble
	Switch  bool   `json:"switch,omitempty"` // it can be switched
	Locked  bool   `json:"locked,omitempty"`
	Confirm string `json:"confirm,omitempty"` // what to ask before it goes off
	On      bool   `json:"on,omitempty"`
	Dead    bool   `json:"dead,omitempty"`
	Opens   Opens  `json:"opens,omitempty"`
}

// Room has the graphs, then every thing that is neither lamp nor plug.
type Room struct {
	Title  string      `json:"title"`
	Graphs []Graph     `json:"graphs,omitempty"`
	Things []RoomThing `json:"things,omitempty"`
}

// Graph is what stands around the line of a reading.
type Graph struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	Alarm bool   `json:"alarm,omitempty"`
	Opens Opens  `json:"opens,omitempty"`
}

// RoomThing is one thing of Room.
type RoomThing struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Text    string   `json:"text"` // "Filter 82% left", a fault, or its state
	Warn    string   `json:"warn,omitempty"`
	Fault   bool     `json:"fault,omitempty"`  // Text is trouble
	Button  bool     `json:"button,omitempty"` // it only switches
	On      bool     `json:"on,omitempty"`
	Dead    bool     `json:"dead,omitempty"`
	Choices []Choice `json:"choices,omitempty"`
	Opens   Opens    `json:"opens,omitempty"` // the chart of a sensor
}

// Choice is a button for a mode. An empty mode switches off.
type Choice struct {
	Name string `json:"name"`
	Mode string `json:"mode,omitempty"`
	On   bool   `json:"on,omitempty"`
}

// Power is the Power page. Shares follow the order of Plugs.
type Power struct {
	Now    string `json:"now"`
	Large  bool   `json:"large,omitempty"` // four digits or a plus need smaller figures
	Today  string `json:"today"`
	Month  string `json:"month"`
	Since  string `json:"since,omitempty"`
	Shares []int  `json:"shares,omitempty"`
	Plugs  []Plug `json:"plugs,omitempty"`
}

// Plug is one plug of the Power page.
type Plug struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Energy  string `json:"energy"` // "0.40 today, 65.5 month"
	Watts   string `json:"watts,omitempty"`
	Locked  string `json:"locked,omitempty"`
	Confirm string `json:"confirm,omitempty"`
	Warn    string `json:"warn,omitempty"`
	On      bool   `json:"on,omitempty"`
	Dead    bool   `json:"dead,omitempty"`
	Opens   Opens  `json:"opens,omitempty"`
}

// Day is the page "Coming up": events, then tasks.
type Day struct {
	TasksID string  `json:"tasksID,omitempty"` // takes ticks and new tasks; "" is no list
	Items   []Item  `json:"items,omitempty"`
	Warn    string  `json:"warn,omitempty"` // the last tick or new task was not taken
	Notice  *Notice `json:"notice,omitempty"`
}

// Item is one event or task.
type Item struct {
	Date   string `json:"date,omitempty"` // "2026-12-24"
	When   string `json:"when,omitempty"` // "Tomorrow"
	Title  string `json:"title"`
	End    string `json:"end,omitempty"` // "9:00 AM"
	TaskID string `json:"taskID,omitempty"`
	Done   bool   `json:"done,omitempty"`
}

// Weather is the Weather page.
type Weather struct {
	Temp   string     `json:"temp,omitempty"`
	Word   string     `json:"word,omitempty"`
	Range  string     `json:"range,omitempty"` // "17° to 26° today"
	Rain   string     `json:"rain,omitempty"`  // "Rain from 10 PM"
	Hours  []int      `json:"hours,omitempty"` // chance of rain in percent, twelve hours
	Peak   string     `json:"peak,omitempty"`  // the highest of them, "up to 70%"
	Marks  []Mark     `json:"marks,omitempty"`
	Days   []DayRange `json:"days,omitempty"`
	Opens  Opens      `json:"opens,omitempty"` // its history
	Notice *Notice    `json:"notice,omitempty"`
}

// Mark names an hour under a chart, counted from its left edge.
type Mark struct {
	Hour int    `json:"hour"`
	Text string `json:"text"`
}

// DayRange is one day of the week ahead. From and To are its place on the week's range, 0 to 1.
type DayRange struct {
	Name string  `json:"name"`
	Rain string  `json:"rain"`
	Low  string  `json:"low"`
	High string  `json:"high"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

// MusicState is what the player does.
type MusicState string

// The states of the player.
const (
	MusicPlaying   MusicState = "playing" // or paused
	MusicIdle      MusicState = "idle"
	MusicSignedOut MusicState = "signed-out"
	MusicUnknown   MusicState = "unknown"
)

// Music is the player. Clients count on from Position at At.
type Music struct {
	ID       string     `json:"id"`
	Service  string     `json:"service"` // "Spotify"
	Account  string     `json:"account,omitempty"`
	State    MusicState `json:"state"`
	Title    string     `json:"title,omitempty"`
	Text     string     `json:"text,omitempty"` // the artist
	Album    string     `json:"album,omitempty"`
	Art      string     `json:"art,omitempty"` // for /api/art/
	Playing  bool       `json:"playing,omitempty"`
	Fixed    bool       `json:"fixed,omitempty"` // it takes no commands
	Position int        `json:"position,omitempty"`
	Length   int        `json:"length,omitempty"`
	At       time.Time  `json:"at,omitzero"`
	Volume   *int       `json:"volume,omitempty"`
	Warn     string     `json:"warn,omitempty"` // the last command was not taken
	Devices  []Device   `json:"devices,omitempty"`
}

// Device is a place music can play.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on,omitempty"`
}

// Account is a sign-in.
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"` // "Google signed out"
	Text     string `json:"text"` // what returns after signing in
	SignedIn bool   `json:"signedIn,omitempty"`
}

// MonthDays is one month of the calendar, fetched when the calendar turns to it.
type MonthDays struct {
	Items []Item `json:"items,omitempty"`
}

// History is the graphs of Room.
type History struct {
	Lines []GraphLine `json:"lines"`
	Marks []Mark      `json:"marks"`
	Since string      `json:"since,omitempty"` // until a day is full
}

// GraphLine is a day of one reading, from 0 at Low to 1 at High; nil is a gap.
type GraphLine struct {
	Points []*float64 `json:"points"`
	High   string     `json:"high,omitempty"`
	Low    string     `json:"low,omitempty"`
}
