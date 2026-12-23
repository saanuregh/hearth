package config

import (
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

type checker struct {
	file     file
	written  func(key ...string) bool // whether the file has it
	kinds    map[string]home.Kind
	out      *Config
	ids      map[string]string // every id and what it names
	mistakes []string
}

func (c *checker) wrong(format string, a ...any) {
	c.mistakes = append(c.mistakes, fmt.Sprintf(format, a...))
}

func (c *checker) unknownKey(key toml.Key, isTable bool) {
	onScreens := []string{"name", "room", "lamps", "moods", "numbers", "graphs", "plugs", "music", "top", "calendar", "kiosk"}
	known := map[string][]string{
		"":        {"home", "rooms", "things", "accounts", "groups", "moods", "screen", "screens"},
		"home":    {"timezone", "location", "clock", "units", "week"},
		"rooms":   {"name", "icon"},
		"groups":  {"name", "icon", "lamps"},
		"screen":  onScreens,
		"screens": onScreens,
	}
	switch {
	case key[0] == "screen" && len(key) == 2 && isTable:
		c.wrong("unknown key %s; another screen is [screens.%s]", key, key[1])
		return
	case key[0] == "screen" && len(key) > 2:
		return // inside of one that was named already
	case key[0] == "rooms" && len(key) == 3 && slices.Contains([]string{"things", "lamps", "devices"}, key[2]):
		c.wrong("unknown key %s; write room = %q in each of its things instead", key, key[1])
		return
	}
	table := ""
	if onScreen := key[0] == "screen" && len(key) == 2 || key[0] == "screens" && len(key) == 3; onScreen && key[len(key)-1] == "rows" {
		c.wrong("unknown key %s; write lamps instead", key)
		return
	}
	if len(key) > 1 {
		table = key[0]
	}
	c.wrong("unknown key %s%s", key, suggest(key[len(key)-1], known[table]))
}

var idPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// claim takes an id for one thing, room, group or mood.
func (c *checker) claim(id, as string) {
	if other, taken := c.ids[id]; taken {
		c.wrong("%s: the id %q is taken by %s", as, id, other)
		return
	}
	if !idPattern.MatchString(id) {
		c.wrong("%s: an id has lower-case letters, digits and dashes", as)
	}
	c.ids[id] = as
}

// oneOf reads a choice with a default, and reports whether it is the second one.
func (c *checker) oneOf(key, value, first, second string) bool {
	if value != "" && value != first && value != second {
		c.wrong("%s must be %q or %q, not %q", key, first, second, value)
	}
	return value == second
}

func (c *checker) home() {
	h, out := c.file.Home, &c.out.House
	z, err := zone(h.Timezone)
	if err != nil {
		c.wrong("%s", err)
	}
	out.Zone = z
	switch at := h.Location; {
	case len(at) != 2:
		c.wrong("home.location must be [latitude, longitude]")
	case !(at[0] >= -90 && at[0] <= 90 && at[1] >= -180 && at[1] <= 180):
		c.wrong("home.location %v is not on Earth; it is [latitude, longitude]", at)
	default:
		out.Latitude, out.Longitude = at[0], at[1]
	}
	out.Clock24 = c.oneOf("home.clock", h.Clock, "12h", "24h")
	out.Fahrenheit = c.oneOf("home.units", h.Units, "metric", "imperial")
	out.Monday = c.oneOf("home.week", h.Week, "sunday", "monday")
}

func (c *checker) things() {
	used := map[netip.Addr]string{}
	for _, id := range slices.Sorted(maps.Keys(c.file.Things)) {
		at, keys := "things."+id, maps.Clone(c.file.Things[id])
		if id == "room" {
			c.wrong("%s: the id %q is taken by a key of moods", at, id)
		}
		c.claim(id, at)
		c.ownAddress(at, keys["address"], used)
		text := func(name string) string {
			v, named := keys[name]
			delete(keys, name)
			s, ok := v.(string)
			if named && (!ok || s == "") {
				c.wrong("%s: %s must be a text", at, name)
			}
			return s
		}
		private, was := c.past(at, keys)
		name, driver := text("name"), text("driver")
		t := Thing{ID: id, Name: name, Room: text("room"), Icon: text("icon"), Confirm: text("confirm"), Locked: text("locked"), Decode: decoder(keys), Private: private, Was: was}
		kind, known := c.kinds[driver]
		if !known {
			c.wrong("%s: unknown driver %q%s", at, driver, suggest(driver, slices.Sorted(maps.Keys(c.kinds))))
			continue
		}
		t.Kind = kind
		if t.Name == "" {
			t.Name = kind.Title
		}
		made, err := kind.New(home.Options{Decode: t.Decode, Place: c.out.House.Place, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			for line := range strings.Lines(err.Error()) {
				c.wrong("%s: %s", at, strings.TrimSpace(line))
			}
			continue
		}
		t.Caps = made.Caps()
		if t.Caps.Class != home.Plug && (t.Confirm != "" || t.Locked != "") {
			c.wrong("%s: only a plug can have confirm or locked", at)
		}
		if t.Confirm != "" && t.Locked != "" {
			c.wrong("%s: a locked plug needs no confirm", at)
		}
		c.icon(at, t.Icon)
		if t.Icon != "" && !t.Caps.Switch {
			c.wrong("%s: only what can be switched has an icon", at)
		}
		if t.Room != "" {
			c.inRoom(at, t.Room)
			if !t.Caps.Device() {
				c.wrong("%s: it stands in no room; remove room", at)
			}
		}
		c.out.Things = append(c.out.Things, t)
	}
	c.formerIDs()
	c.single("a forecast", func(c home.Caps) bool { return c.Forecast })
	c.single("tasks", func(c home.Caps) bool { return c.Tasks })
}

// past reads what the history should know about a thing.
func (c *checker) past(at string, keys map[string]any) (private bool, was []string) {
	if value, named := keys["history"]; named {
		keep, ok := value.(bool)
		if !ok {
			c.wrong("%s: history must be true or false", at)
		}
		private = ok && !keep
	}
	if value, named := keys["was"]; named {
		all, ok := value.([]any)
		for _, v := range all {
			id, isText := v.(string)
			was, ok = append(was, id), ok && isText
		}
		if !ok || len(was) == 0 {
			c.wrong("%s: was must be a list of ids, such as [\"old-lamp\"]", at)
		}
	}
	delete(keys, "history")
	delete(keys, "was")
	return private, was
}

// formerIDs refuses a former id that something else has, because two things would share one history.
func (c *checker) formerIDs() {
	taken := map[string]string{}
	for _, t := range c.out.Things {
		at := "things." + t.ID
		for _, id := range t.Was {
			if _, present := c.file.Things[id]; present {
				c.wrong("%s: was names %q, which is a thing of its own", at, id)
			} else if other := taken[id]; other != "" {
				c.wrong("%s: was names %q, as %s does already", at, id, other)
			}
			taken[id] = at
		}
	}
}

// ownAddress refuses a second thing for one device, which would get around the confirm or locked of the first.
func (c *checker) ownAddress(at string, address any, used map[netip.Addr]string) {
	text, _ := address.(string)
	ip, err := netip.ParseAddr(text)
	if err != nil {
		return // the driver says what is wrong with it
	}
	ip = ip.Unmap()
	if other, taken := used[ip]; taken {
		c.wrong("%s: the address %s belongs to %s already", at, ip, other)
		return
	}
	used[ip] = at
}

// single refuses a second thing of a kind the screens have one place for.
func (c *checker) single(what string, has func(home.Caps) bool) {
	first := ""
	for _, t := range c.out.Things {
		switch {
		case !has(t.Caps):
		case first == "":
			first = t.ID
		default:
			c.wrong("things.%s: %s come from things.%s already, and there is one place for them", t.ID, what, first)
		}
	}
}

// broken reports whether an id names a thing whose own mistake was reported, so that nothing else complains about it.
func (c *checker) broken(id string) bool {
	_, named := c.file.Things[id]
	return named && c.out.Thing(id) == nil
}

func (c *checker) thingIDs(fits func(Thing) bool) (ids []string) {
	for _, t := range c.out.Things {
		if fits(t) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

func (c *checker) accounts() {
	needed := map[string]string{}
	for _, k := range c.kinds {
		if k.Account != "" {
			needed[k.Account] = ""
		}
	}
	for _, t := range c.out.Things {
		if a := t.Kind.Account; a != "" && needed[a] == "" {
			needed[a] = t.ID
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.file.Accounts)) {
		if _, known := needed[id]; !known {
			c.wrong("accounts: unknown account %q%s", id, suggest(id, slices.Sorted(maps.Keys(needed))))
			continue
		}
		c.out.Accounts[id] = Client{ID: c.file.Accounts[id]}
	}
	for _, id := range slices.Sorted(maps.Keys(needed)) {
		if by := needed[id]; by != "" && c.out.Accounts[id].ID == "" {
			c.wrong("accounts.%s is missing: things.%s needs the client id of a %s app", id, by, id)
		}
	}
}

func (c *checker) groups() {
	isLight := func(t Thing) bool { return t.Caps.Class == home.Light }
	for _, id := range slices.Sorted(maps.Keys(c.file.Groups)) {
		g, at := c.file.Groups[id], "groups."+id
		c.claim(id, at)
		if g.Name == "" {
			c.wrong("%s: name is missing", at)
		}
		if len(g.Lamps) == 0 {
			c.wrong("%s: lamps is empty", at)
		}
		c.icon(at, g.Icon)
		for i, lamp := range g.Lamps {
			t := c.out.Thing(lamp)
			switch {
			case c.broken(lamp):
			case t == nil:
				c.wrong("%s: there is no thing %q%s", at, lamp, suggest(lamp, c.thingIDs(isLight)))
			case !isLight(*t):
				c.wrong("%s: %q is not a light", at, lamp)
			case slices.Contains(g.Lamps[:i], lamp):
				c.wrong("%s: %q is named twice", at, lamp)
			}
		}
		c.out.Groups[id] = g
	}
}

func (c *checker) moods() {
	for _, id := range slices.Sorted(maps.Keys(c.file.Moods)) {
		at, keys := "moods."+id, c.file.Moods[id]
		c.claim(id, at)
		mood := home.Mood{ID: id, Sets: map[string]home.Settings{}}
		mood.Name, _ = keys["name"].(string)
		if mood.Name == "" {
			c.wrong("%s: name is missing", at)
		}
		if value, named := keys["room"]; named {
			mood.Room, _ = value.(string)
			c.inRoom(at, mood.Room)
		}
		for _, thing := range slices.Sorted(maps.Keys(keys)) {
			if thing == "name" || thing == "room" {
				continue
			}
			t := c.out.Thing(thing)
			_, group := c.file.Groups[thing]
			switch {
			case c.broken(thing):
				continue
			case c.isRoom(thing):
				c.wrong("%s: %q is a room; name its lamps", at, thing)
				continue
			case group:
				c.wrong("%s: %q is a group; name its lamps", at, thing)
				continue
			case t == nil:
				c.wrong("%s: there is no thing %q%s", at, thing, suggest(thing, c.thingIDs(func(t Thing) bool { return t.Caps.Settable() })))
				continue
			}
			if mood.Room != "" && t.Room != mood.Room && c.isRoom(mood.Room) && c.placed(thing) {
				where := "no room"
				if t.Room != "" {
					where = fmt.Sprintf("the room %q", t.Room)
				}
				c.wrong("%s: %q is in %s, but this mood is for %q", at, thing, where, mood.Room)
			}
			set, err := settings(keys[thing])
			if err == nil {
				err = t.Caps.Check(home.Change{Settings: set})
			}
			switch {
			case err != nil:
				c.wrong("%s: %s: %s", at, thing, err)
			case t.Locked != "":
				c.wrong("%s: %s is locked", at, thing)
			case t.Confirm != "" && set.On != nil && !*set.On:
				c.wrong("%s: %s asks before it goes off, which a mood cannot do", at, thing)
			}
			mood.Sets[thing] = set
		}
		if _, lit := c.out.Groups[mood.Room]; mood.Room != "" && len(mood.Sets) == 0 && !lit && c.isRoom(mood.Room) && c.allPlaced() {
			c.wrong("%s: the room %q has no lamp, so name things in it", at, mood.Room)
		}
		c.out.Moods = append(c.out.Moods, mood)
	}
}

// settings reads what a mood sets on one thing, such as { level = 45, white = 0.12 }.
func settings(value any) (home.Settings, error) {
	keys, ok := value.(map[string]any)
	if !ok {
		return home.Settings{}, fmt.Errorf("must be a table such as { level = 45 }")
	}
	var set struct {
		On    *bool
		Level *int
		White *float64
		Color *look.RGB
		Mode  *home.Mode
	}
	if err := decoder(keys)(&set); err != nil {
		return home.Settings{}, err
	}
	out := home.Settings{On: set.On, Level: set.Level, Mode: set.Mode}
	switch {
	case set.White != nil && set.Color != nil:
		return out, fmt.Errorf("white and color exclude each other")
	case set.White != nil:
		out.Color = &home.Color{White: true, Warmth: *set.White}
	case set.Color != nil:
		out.Color = &home.Color{RGB: *set.Color}
	}
	return out, nil
}

// suggest names the closest known word when it is close enough to be meant.
func suggest(word string, known []string) string {
	best, at := "", max(2, len(word)/3)+1
	for _, k := range known {
		if d := distance(word, k); d < at {
			best, at = k, d
		}
	}
	if best == "" || word == "" {
		return ""
	}
	return fmt.Sprintf("; did you mean %q?", best)
}

// distance counts the letters to add, drop or replace to get from one word to the other.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		corner := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := corner
			if a[i] != b[j] {
				cost = 1 + min(corner, row[j], row[j+1])
			}
			corner, row[j+1] = row[j+1], cost
		}
	}
	return row[len(b)]
}
