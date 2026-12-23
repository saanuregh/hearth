// Package config reads Hearth's one TOML file and its secrets, and explains every mistake in them.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/saanuregh/hearth/internal/home"
)

// Config is a checked config.
type Config struct {
	House    home.House
	Things   []Thing           // by id
	Rooms    []home.Room       // by name
	Groups   map[string]Group  // also the lamps of each room that has some
	Moods    []home.Mood       // by id, also those on no screen
	Screens  []home.Screen     // first the one of a client that names none
	Graphs   []home.Source     // of all screens, each once
	Accounts map[string]Client // by account id, such as "google"
	Warnings []string
}

// Thing is one device or service, ready for its driver.
type Thing struct {
	ID, Name, Icon  string
	Room            string // its id; "" is no room
	Kind            home.Kind
	Caps            home.Caps
	Confirm, Locked string
	Private         bool     // the history leaves it out
	Was             []string // the ids it had before
	Decode          func(any) error
	Key             string // from the secrets; "" when it is missing or not needed
}

// IDs are the id of a thing and those it had before.
func (t *Thing) IDs() []string { return append([]string{t.ID}, t.Was...) }

// Group is several lights that act as one.
type Group struct {
	Name, Icon string
	Lamps      []string
}

// Client is Hearth's own registration with a service that needs a sign-in.
type Client struct{ ID, Secret string }

type file struct {
	Home struct {
		Timezone string
		Location []float64
		Clock    string
		Units    string
		Week     string
	}
	Things   map[string]map[string]any
	Accounts map[string]string
	Rooms    map[string]struct{ Name, Icon string }
	Groups   map[string]Group
	Moods    map[string]map[string]any
	Screen   screen
	Screens  map[string]screen
}

type screen struct {
	Name, Room, Music, Top               string
	Lamps, Moods, Numbers, Graphs, Plugs []string
	Calendar, Kiosk                      bool
}

// Load reads and checks a config file.
func Load(path string, kinds []home.Kind) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(data, kinds)
	if err != nil {
		return nil, fmt.Errorf("%s:\n%w", path, err)
	}
	return c, nil
}

// Parse checks a config. Its error names every mistake, one a line.
func Parse(data []byte, kinds []home.Kind) (*Config, error) {
	var f file
	meta, err := toml.Decode(string(data), &f)
	if err != nil {
		if at, ok := errors.AsType[toml.ParseError](err); ok {
			return nil, fmt.Errorf("At line %d, column %d: %s", at.Position.Line, at.Position.Col, withoutValues(at.Message))
		}
		return nil, err
	}
	c := &checker{
		file: f, written: writtenIn(meta), kinds: map[string]home.Kind{}, out: &Config{Groups: map[string]Group{}, Accounts: map[string]Client{}},
		ids: map[string]string{"off": "the built-in mood", "name": "a key of moods"},
	}
	for _, k := range kinds {
		c.kinds[k.Name] = k
	}
	for _, key := range meta.Undecoded() {
		// What stands in a thing or a mood is read later, by its driver or its things.
		if free := key[0] == "things" || key[0] == "moods"; !free {
			c.unknownKey(key, meta.Type(key...) == "Hash")
		}
	}
	c.home()
	c.things()
	c.accounts()
	c.groups()
	c.rooms()
	c.moods()
	c.screens()
	if len(c.mistakes) > 0 {
		return nil, errors.New(strings.Join(c.mistakes, "\n"))
	}
	return c.out, nil
}

// writtenIn reports whether a key stands in the file. Like the decoder, it takes "Room" for "room".
func writtenIn(meta toml.MetaData) func(key ...string) bool {
	path := func(key []string) string { return strings.ToLower(strings.Join(key, "\x00")) }
	all := map[string]bool{}
	for _, key := range meta.Keys() {
		all[path(key)] = true
	}
	return func(key ...string) bool { return all[path(key)] }
}

var valueInMessage = regexp.MustCompile(`'[^']*'|"(?:[^"\\]|\\.)*"|^\S+ is out of`)

// withoutValues takes the text of the file out of a parser's message, because it may be a device id. Keys, single
// characters and quotation marks stay.
func withoutValues(message string) string {
	if strings.HasPrefix(message, "Key ") {
		return message
	}
	return valueInMessage.ReplaceAllStringFunc(message, func(found string) string {
		inside := strings.TrimPrefix(strings.Trim(found, `"'`), `\`)
		switch {
		case strings.HasSuffix(found, " is out of"):
			return "the number is out of"
		case utf8.RuneCountInString(inside) > 1:
			return "a text"
		}
		return found
	})
}

// Thing finds a thing by its id; nil when there is none.
func (c *Config) Thing(id string) *Thing {
	i := slices.IndexFunc(c.Things, func(t Thing) bool { return t.ID == id })
	if i < 0 {
		return nil
	}
	return &c.Things[i]
}

// Room is the name of a room; "" for none.
func (c *Config) Room(id string) string {
	i := slices.IndexFunc(c.Rooms, func(r home.Room) bool { return r.ID == id })
	if i < 0 {
		return ""
	}
	return c.Rooms[i].Name
}

// ReadSecrets adds the keys and client secrets of a secrets file. A key for nothing is a mistake; a missing key only
// marks its thing.
func (c *Config) ReadSecrets(path string) error {
	var secrets struct {
		Keys, Accounts map[string]string
	}
	meta, err := DecodeSecrets(path, &secrets)
	if err != nil {
		return err
	}
	var wrong []string
	for _, key := range meta.Undecoded() {
		wrong = append(wrong, fmt.Sprintf("%s: unknown key %s", path, key))
	}
	for _, id := range slices.Sorted(maps.Keys(secrets.Keys)) {
		t := c.Thing(id)
		switch {
		case t == nil:
			wrong = append(wrong, fmt.Sprintf("%s: [keys] names %q, which is not a thing", path, id))
		case !t.Kind.Secret:
			wrong = append(wrong, fmt.Sprintf("%s: [keys] names %q, which needs no key", path, id))
		default:
			t.Key = secrets.Keys[id]
		}
	}
	for _, id := range slices.Sorted(maps.Keys(secrets.Accounts)) {
		client, ok := c.Accounts[id]
		if !ok {
			wrong = append(wrong, fmt.Sprintf("%s: [accounts] names %q, which the config does not", path, id))
			continue
		}
		client.Secret = secrets.Accounts[id]
		c.Accounts[id] = client
	}
	if len(wrong) > 0 {
		return errors.New(strings.Join(wrong, "\n"))
	}
	return nil
}

// DecodeSecrets fills a struct of texts from a secrets file. No error shows a line of the file.
func DecodeSecrets(path string, into any) (toml.MetaData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return toml.MetaData{}, err
	}
	meta, err := toml.Decode(string(data), into)
	if err != nil {
		// The message of a parse error may quote the line, and with it a key.
		if at, ok := errors.AsType[toml.ParseError](err); ok {
			return meta, fmt.Errorf("%s: line %d is not valid TOML", path, at.Position.Line)
		}
		return meta, fmt.Errorf("%s: a value is not text", path)
	}
	return meta, nil
}

// decoder returns a function that fills a driver's struct from its keys and refuses the ones it does not know.
func decoder(keys map[string]any) func(any) error {
	return func(into any) error {
		var text bytes.Buffer
		if err := toml.NewEncoder(&text).Encode(keys); err != nil {
			return err
		}
		meta, err := toml.Decode(text.String(), into)
		if err != nil {
			if at, ok := errors.AsType[toml.ParseError](err); ok {
				return fmt.Errorf("%s: %s", at.LastKey, at.Message)
			}
			return err
		}
		var wrong []error
		for _, key := range meta.Undecoded() {
			if len(key) == 1 {
				wrong = append(wrong, fmt.Errorf("unknown key %q%s", key[0], suggest(key[0], keysOf(into))))
			}
		}
		return errors.Join(wrong...)
	}
}

func keysOf(into any) []string {
	names := []string{"driver", "name", "room", "icon", "confirm", "locked", "history", "was"}
	for field := range reflect.TypeOf(into).Elem().Fields() {
		names = append(names, strings.ToLower(field.Name))
	}
	return names
}

func zone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, errors.New("home.timezone is missing, such as \"Europe/Berlin\"")
	}
	z, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("home.timezone %q is not known", name)
	}
	return z, nil
}
