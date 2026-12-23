package weather

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/look"
)

var zone = time.FixedZone("home", 5*3600+1800)

func options(services *fake.Services, key string) home.Options {
	return home.Options{
		Decode: func(any) error { return nil }, Key: key, HTTP: &http.Client{Transport: services},
		Place: home.Place{Latitude: 52.523456, Longitude: 13.409876, Zone: zone}, Log: slog.New(slog.DiscardHandler),
	}
}

func TestDriver(t *testing.T) {
	drivertest.Run(t, drivertest.Case{
		Kind: PirateWeather, Refused: home.ErrWrongKey, Bubble: true, Patience: 16 * time.Minute,
		Start: func(testing.TB) drivertest.Fake {
			services := fake.New(func() time.Time { return time.Now().In(zone) })
			return drivertest.Fake{
				Options: options(services, "key"), Wrong: options(services, fake.WrongKey),
				Contacted: func() bool { return len(services.Requests()) > 0 },
				Silence:   func() { services.Silence(fake.PirateWeather, true) },
			}
		},
	})
}

// run starts the driver at a time of the invented home and returns its states and its end.
func run(t *testing.T, o home.Options) (<-chan home.State, <-chan error) {
	d, err := PirateWeather.New(o)
	if err != nil {
		t.Fatal(err)
	}
	states, ended := make(chan home.State, 100), make(chan error, 1)
	go func() {
		ended <- d.Run(t.Context(), home.Session{Publish: func(s home.State) { states <- s }})
	}()
	synctest.Wait()
	return states, ended
}

func TestForecast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Date(2026, 12, 23, 19, 12, 40, 0, zone)
		time.Sleep(time.Until(now))
		services := fake.New(func() time.Time { return time.Now().In(zone) })
		f := services.Forecast()
		f.Chances = []float64{0, 0.1, 0.35, 0.8}
		f.Days[1].Low, f.Days[1].High = 12, 9 // the night after is warmer than the day
		services.SetForecast(f)
		states, _ := run(t, options(services, "key"))
		got := (<-states).Forecast
		if !got.At.Equal(now) || got.Sky != look.Clear || got.Word != "" || got.Temperature != 21 {
			t.Errorf("now: %+v", got)
		}
		if len(got.Hours) < 24 || got.Hours[0].At.After(now) || !got.Hours[0].At.Add(time.Hour).After(now) || got.Hours[2].Rain != 0.35 || got.Hours[9].Rain != 0.8 {
			t.Errorf("hours: %+v", got.Hours)
		}
		today := time.Date(2026, 12, 23, 0, 0, 0, 0, zone)
		if len(got.Days) != 8 || !got.Days[0].Date.Equal(today) || got.Days[0] != (home.Day{Date: got.Days[0].Date, Low: 17, High: 26}) {
			t.Errorf("days: %+v", got.Days)
		}
		if got.Days[1].Low != 9 || got.Days[1].High != 12 || !got.Days[7].Date.Equal(today.AddDate(0, 0, 7)) {
			t.Errorf("days: %+v", got.Days)
		}
		if asked := services.Requests()[0]; !strings.HasSuffix(asked, "/52.52,13.41") {
			t.Errorf("the service was told more of the place than it needs: %s", asked)
		}
		time.Sleep(15*time.Minute + time.Second)
		if len(states) != 1 {
			t.Errorf("%d more forecasts after a quarter of an hour", len(states))
		}
	})
}

func TestIcons(t *testing.T) {
	log := &strings.Builder{}
	d := &driver{options: home.Options{Log: slog.New(slog.NewTextHandler(log, nil))}}
	cloud := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		icon  string
		cloud *float64
		sky   look.Sky
		word  string
	}{
		{"clear-day", nil, look.Clear, ""}, {"clear-night", nil, look.Clear, ""},
		{"partly-cloudy-day", nil, look.Partly, ""}, {"partly-cloudy-night", nil, look.Partly, ""},
		{"cloudy", nil, look.Cloud, ""}, {"rain", nil, look.Rain, ""}, {"fog", nil, look.Fog, ""},
		{"snow", nil, look.Rain, "Snow"}, {"sleet", nil, look.Rain, "Sleet"}, {"hail", nil, look.Rain, "Hail"},
		{"thunderstorm", nil, look.Rain, "Storm"},
		{"wind", cloud(0.1), look.Clear, "Wind"}, {"wind", cloud(0.5), look.Partly, "Wind"}, {"wind", cloud(0.9), look.Cloud, "Wind"},
		{"wind", nil, look.Cloud, "Wind"}, {"none", nil, look.Cloud, ""}, {"none", nil, look.Cloud, ""},
	} {
		if sky, word := d.sky(c.icon, c.cloud); sky != c.sky || word != c.word {
			t.Errorf("%s: %s, %q", c.icon, sky, word)
		}
	}
	if n := strings.Count(log.String(), "icon=none"); n != 1 {
		t.Errorf("an unknown icon was logged %d times", n)
	}
}

func TestMissingValues(t *testing.T) {
	d := &driver{options: home.Options{Place: home.Place{Zone: zone}, Log: slog.New(slog.DiscardHandler)}}
	const good = `"currently":{"time":1766490000,"icon":"rain","temperature":0}`
	for name, text := range map[string]string{
		"nothing":        `{}`,
		"no temperature": `{"currently":{"time":1766490000,"icon":"rain","temperature":-999}}`,
		"no hours":       `{` + good + `,"daily":{"data":[{"time":1766490000,"precipProbability":0,"temperatureHigh":2,"temperatureLow":1}]}}`,
		"no days":        `{` + good + `,"hourly":{"data":[{"time":1766490000,"precipProbability":0}]}}`,
	} {
		var a answer
		if err := json.Unmarshal([]byte(text), &a); err != nil {
			t.Fatal(err)
		}
		if f, err := d.forecast(a); err == nil {
			t.Errorf("%s gives %+v", name, f)
		}
	}
	var a answer
	err := json.Unmarshal([]byte(`{`+good+`,"hourly":{"data":[{"time":1766490000,"precipProbability":-999},{"time":1766493600,"precipProbability":0}]},
		"daily":{"data":[{"time":1766490000,"precipProbability":0,"temperatureHigh":0,"temperatureLow":-3}]}}`), &a)
	if f, bad := d.forecast(a); errors.Join(err, bad) != nil || len(f.Hours) != 1 || f.Temperature != 0 || f.Days[0].High != 0 {
		t.Errorf("zero is a value and -999 is none: %+v, %v", f, bad)
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(func() time.Time { return time.Now().In(zone) })
		services.RateLimit(fake.PirateWeather, time.Hour)
		_, ended := run(t, options(services, "key"))
		later, ok := errors.AsType[*home.RetryAt](<-ended)
		if !ok || !later.At.Equal(time.Now().Add(time.Hour)) {
			t.Errorf("%+v", later)
		}
	})
}

func TestKeyIsNeverRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(func() time.Time { return time.Now().In(zone) })
		services.Silence(fake.PirateWeather, true)
		_, ended := run(t, options(services, "very secret/key"))
		if err := <-ended; err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v", err)
		}
	})
}
