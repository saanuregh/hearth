package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/home"
)

const example = "../../examples/home.toml"

func TestCheckAcceptsExample(t *testing.T) {
	var out, warnings strings.Builder
	if err := check(example, &out, &warnings); err != nil {
		t.Fatal(err)
	}
	if warnings.Len() > 0 {
		t.Errorf("warnings: %s", warnings.String())
	}
	for _, want := range []string{"light-main = ", "power-pc = ", "purifier = ", "weather = "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the expected secrets lack %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "spotify = ") {
		t.Error("spotify needs a sign-in, not a key")
	}
}

func TestCheckExplainsEveryMistake(t *testing.T) {
	data, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"syntax":                   {`clock = "12h"`, `clock = 12h`, "line 6"},
		"unknown table":            {`[screen]`, "[scren]\n[screen]", `unknown key scren; did you mean "screen"?`},
		"unknown key":              {`clock = "12h"`, `clok = "12h"`, `unknown key home.clok; did you mean "clock"?`},
		"unknown key of a thing":   {`version = "3.5"`, `verson = "3.5"`, `things.light-main: unknown key "verson"; did you mean "version"?`},
		"clock":                    {`clock = "12h"`, `clock = "13h"`, `home.clock must be "12h" or "24h", not "13h"`},
		"units":                    {`units = "metric"`, `units = "si"`, `home.units must be`},
		"week":                     {`week = "sunday"`, `week = "friday"`, `home.week must be`},
		"time zone":                {`"Europe/Berlin"`, `"Europe/Berlim"`, `home.timezone "Europe/Berlim" is not known`},
		"no time zone":             {`timezone = "Europe/Berlin"`, ``, `home.timezone is missing`},
		"place":                    {`[52.52, 13.40]`, `[152.52, 13.40]`, `not on Earth`},
		"no place":                 {`[52.52, 13.40]`, `[52.52]`, `home.location must be [latitude, longitude]`},
		"driver":                   {`driver = "spotify"`, `driver = "spotfy"`, `things.spotify: unknown driver "spotfy"; did you mean "spotify"?`},
		"address":                  {`"192.0.2.11"`, `"lamp"`, `things.light-main: address "lamp" is not an IP address`},
		"version":                  {`version = "3.5"`, `version = "3.6"`, `things.light-main: version must be`},
		"has":                      {`["dim", "white", "color"]`, `["dim", "whit"]`, `things.light-main: has must be some of`},
		"type of a key":            {`version = "3.5"`, `version = 3.5`, `things.light-main: `},
		"calendars":                {`calendars = "all"`, `calendars = "work"`, `things.calendar: calendars must be`},
		"id":                       {`[things.purifier]`, `[things.Purifier]`, `things.Purifier: an id has lower-case letters`},
		"id used twice":            {`[groups.mood]`, `[groups.purifier]`, `groups.purifier: the id "purifier" is taken by things.purifier`},
		"id of the built-in mood":  {`[moods.film]`, `[moods.off]`, `the id "off" is taken by the built-in mood`},
		"thing called name":        {`[things.weather]`, `[things.name]`, `things.name: the id "name" is taken`},
		"confirm on a lamp":        {`version = "3.5"`, "version = \"3.5\"\nconfirm = \"Sure?\"", `things.light-main: only a plug can have confirm or locked`},
		"second forecast":          {`[things.calendar]`, "[things.zweather]\ndriver = \"pirate-weather\"\n[things.calendar]", `things.zweather: a forecast come from things.weather already`},
		"second task list":         {`[things.calendar]`, "[things.work]\ndriver = \"google-tasks\"\n[things.calendar]", `tasks come from things.tasks already`},
		"account":                  {`spotify = "client-id"`, ``, `accounts.spotify is missing: things.spotify needs the client id`},
		"unknown account":          {`spotify = "client-id"`, "spotify = \"client-id\"\nspotfy = \"x\"", `accounts: unknown account "spotfy"; did you mean "spotify"?`},
		"group of a plug":          {`"light-mood-neon"]`, `"power-pc"]`, `groups.mood: "power-pc" is not a light`},
		"group of nothing":         {`"light-mood-neon"]`, `"light-mood-nen"]`, `groups.mood: there is no thing "light-mood-nen"; did you mean "light-mood-neon"?`},
		"group without a name":     {"[groups.mood]\nname = \"Mood\"", "[groups.mood]", `groups.mood: name is missing`},
		"mood of nothing":          {`light-main = { level = 90`, `light-man = { level = 90`, `moods.work: there is no thing "light-man"; did you mean "light-main"?`},
		"mood of a group":          {`light-main = { level = 90`, `mood = { level = 90`, `"mood" is a group; name its lamps`},
		"mood beyond a lamp":       {`light-main = { level = 90`, `light-main = { level = 900`, `moods.work: light-main: level must be 1 to 100`},
		"mood with a wrong key":    {`light-main = { level = 90`, `light-main = { levl = 90`, `moods.work: light-main: unknown key "levl"; did you mean "level"?`},
		"mood with a wrong colour": {`"#ff8a62"`, `"orange"`, `moods.evening: light-mood-bar: `},
		"mood with two colours":    {`white = 0.5 }`, `white = 0.5, color = "#ffffff" }`, `exclude each other`},
		"mood that cuts power":     {`light-main = { level = 90, white = 0.5 }`, `power-pc = { on = false }`, `power-pc asks before it goes off`},
		"mood of a locked plug":    {`light-main = { level = 90, white = 0.5 }`, `power-accessories-1 = { on = true }`, `power-accessories-1 is locked`},
		"locked lamp":              {`lamps = ["light-main", "mood"]`, `lamps = ["power-accessories-1"]`, `screen.lamps: "power-accessories-1" is locked`},
		"lamp that cannot switch":  {`lamps = ["light-main", "mood"]`, `lamps = ["weather"]`, `screen.lamps: "weather" cannot be switched`},
		"lamp of nothing":          {`lamps = ["light-main", "mood"]`, `lamps = ["mod"]`, `there is no thing, group or room "mod"; did you mean "mood"?`},
		"lamp named twice":         {`lamps = ["light-main", "mood"]`, `lamps = ["mood", "mood"]`, `screen.lamps: "mood" is named twice`},
		"too many lamps":           {`lamps = ["light-main", "mood"]`, `lamps = ["light-main", "mood", "power-pc", "purifier"]`, `screen.lamps: 3 fit on the screen, not 4`},
		"mood that is not there":   {`moods = ["work"`, `moods = ["wrk"`, `there is no mood "wrk"; did you mean "work"?`},
		"number of nothing":        {`numbers = ["purifier.temperature"`, `numbers = ["purifier.temprature"`, `nothing measures "purifier.temprature"; did you mean "purifier.temperature"?`},
		"graph of nothing":         {`graphs = ["purifier.temperature"`, `graphs = ["light-main.power"`, `screen.graphs: nothing measures "light-main.power"`},
		"plug that is none":        {`plugs = ["power-pc"`, `plugs = ["light-main"`, `screen.plugs: there is no plug "light-main"`},
		"music that is none":       {`music = "spotify"`, `music = "weather"`, `screen.music: "weather" does not play music`},
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Count(string(data), c.old) == 0 {
				t.Fatalf("the example lacks %q", c.old)
			}
			_, err := config.Parse([]byte(strings.Replace(string(data), c.old, c.new, 1)), kinds)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got: %v\nwant: %s", err, c.want)
			}
		})
	}
}

func TestMoodMayNameAnyThing(t *testing.T) {
	data, _ := os.ReadFile(example)
	text := strings.Replace(string(data), `name = "Film"`, "name = \"Film\"\npurifier = { mode = \"quiet\" }", 1)
	c, err := config.Parse([]byte(text), kinds)
	if err != nil {
		t.Fatal(err)
	}
	if mode := c.Moods[1].Sets["purifier"].Mode; mode == nil || *mode != home.Mode("quiet") {
		t.Errorf("Film sets the purifier to %v", mode)
	}
}

func TestSecrets(t *testing.T) {
	read := func(t *testing.T, text string) (*config.Config, error) {
		c, err := config.Load(example, kinds)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "secrets.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return c, c.ReadSecrets(path)
	}
	c, err := read(t, "[keys]\nlight-main = \"k1\"\n[accounts]\ngoogle = \"s1\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.Thing("light-main").Key != "k1" || c.Accounts["google"].Secret != "s1" || c.Thing("power-pc").Key != "" {
		t.Error("the secrets did not reach their things")
	}
	for text, want := range map[string]string{
		"[keys]\nlight-man = \"k1\"":  `names "light-man", which is not a thing`,
		"[keys]\nspotify = \"k1\"":    `needs no key`,
		"[keys]\nlight-main = \"hush": `line 2 is not valid TOML`,
		"[keys]\nlight-main = 12345":  `is not text`,
	} {
		_, err := read(t, text)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %v, want %s", text, err, want)
		}
		if err != nil && (strings.Contains(err.Error(), "hush") || strings.Contains(err.Error(), "12345")) {
			t.Errorf("the error shows the key: %v", err)
		}
	}
}
