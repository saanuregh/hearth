package config

import (
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
)

const place = "[home]\ntimezone = \"Europe/Berlin\"\nlocation = [52.52, 13.40]\n"

// kinds are two drivers with an address each.
var kinds = func() (all []home.Kind) {
	for _, name := range []string{"plug", "fan"} {
		all = append(all, home.Kind{Name: name, Title: name, New: func(o home.Options) (home.Driver, error) {
			var s struct{ Address, Device string }
			return &drivertest.Script{Can: home.Caps{Class: home.Plug, Switch: true}}, o.Decode(&s)
		}})
	}
	return all
}()

func TestOneThingPerAddress(t *testing.T) {
	two := func(driver, first, second string) string {
		return place + "[things.router]\ndriver = \"plug\"\nlocked = \"It feeds the router\"\naddress = \"" + first +
			"\"\n[things.heater]\ndriver = \"" + driver + "\"\naddress = \"" + second + "\"\n"
	}
	for _, c := range []struct {
		text string
		same bool
	}{
		{two("plug", "192.0.2.21", "192.0.2.21"), true},
		{two("fan", "192.0.2.21", "192.0.2.21"), true},
		{two("plug", "192.0.2.21", "::ffff:192.0.2.21"), true},
		{two("plug", "2001:db8::a", "2001:DB8:0::A"), true},
		{two("plug", "192.0.2.21", "192.0.2.22"), false},
		{two("plug", "", ""), false}, // each has its own mistake
	} {
		_, err := Parse([]byte(c.text), kinds)
		if !c.same {
			if err != nil {
				t.Errorf("%v for\n%s", err, c.text)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "things.router") || !strings.Contains(err.Error(), "things.heater") {
			t.Errorf("got %v for\n%s", err, c.text)
		}
	}
}

func TestSyntaxErrorShowsNoLine(t *testing.T) {
	const id = "bf0123456789"
	for value, want := range map[string]string{
		`"` + id:                  "strings cannot contain newlines",
		id:                        "expected value",
		id[2:]:                    "Invalid integer",
		"99999999999999999999999": "out of range",
		"12.34.56":                "Invalid float",
		"true" + id:               "expected",
	} {
		_, err := Parse([]byte(place+"[things.lamp]\ndevice = "+value+"\naddress = \"192.0.2.11\"\n"), kinds)
		if err == nil {
			t.Fatalf("%s is accepted", value)
		}
		text := err.Error()
		if !strings.Contains(text, "line 5, column ") || !strings.Contains(text, want) || strings.Contains(text, "\n") {
			t.Errorf("%s gives %q, want %q", value, text, want)
		}
		for _, secret := range []string{strings.Trim(value, `"`), id[2:], "192.0.2.11", "device"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s gives away %q: %q", value, secret, text)
			}
		}
	}
	_, err := Parse([]byte(place+"[home]\n"), kinds)
	if err == nil || !strings.Contains(err.Error(), "'home' has already been defined") {
		t.Errorf("a table twice gives %v", err)
	}
	for text, want := range map[string]string{
		"[things.a}\n": `expected '.' or ']' to end table name, but got '}' instead`,
		"a = \n":       `expected value but found '\n' instead`,
		`a = """x`:     `expected '"""'`,
		`a = "\xzz"`:   `expected two hexadecimal digits after '\x', but got a text instead`,
	} {
		if _, err := Parse([]byte(place+text), kinds); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %v, want %s", text, err, want)
		}
	}
}

func TestHistoryOfAThing(t *testing.T) {
	plug := func(id, more string) string { return "[things." + id + "]\ndriver = \"plug\"\n" + more + "\n" }
	c, err := Parse([]byte(place+plug("desk", "was = [\"lamp\", \"old-desk\"]")+plug("door", "history = false")), kinds)
	if err != nil {
		t.Fatal(err)
	}
	if desk, door := c.Thing("desk"), c.Thing("door"); desk.Private || len(desk.Was) != 2 || desk.Was[1] != "old-desk" || !door.Private {
		t.Errorf("got %+v and %+v", desk, door)
	}
	for text, want := range map[string]string{
		plug("desk", "was = [\"door\"]") + plug("door", ""):               `was names "door", which is a thing of its own`,
		plug("desk", "was = [\"desk\"]"):                                  `was names "desk", which is a thing of its own`,
		plug("desk", "was = [\"old\"]") + plug("door", "was = [\"old\"]"): `was names "old", as things.desk does already`,
		plug("desk", "was = \"old\""):                                     "was must be a list of ids",
		plug("desk", "was = []"):                                          "was must be a list of ids",
		plug("desk", "history = \"no\""):                                  "history must be true or false",
	} {
		if _, err := Parse([]byte(place+text), kinds); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q for\n%s", err, want, text)
		}
	}
}
