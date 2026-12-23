package weather

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
	"github.com/saanuregh/hearth/internal/look"
)

const poll = 15 * time.Minute

// Run publishes a forecast at each poll.
func (d *driver) Run(ctx context.Context, s home.Session) error {
	if d.options.Key == "" {
		return fmt.Errorf("there is no key: %w", home.ErrWrongKey)
	}
	for {
		f, err := d.read(ctx)
		if err != nil {
			return err
		}
		s.Publish(home.State{Forecast: f})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

// The service leaves out what it does not know, or gives missing for it.
type answer struct {
	Currently struct {
		Time        int64
		Icon        string
		Temperature *float64
		CloudCover  *float64
	}
	Hourly struct {
		Data []struct {
			Time              int64
			PrecipProbability *float64
		}
	}
	Daily struct {
		Data []struct {
			Time                            int64
			PrecipProbability               *float64
			TemperatureHigh, TemperatureLow *float64
		}
	}
}

const missing = -999

func known(v *float64) bool { return v != nil && *v != missing }

func (d *driver) read(ctx context.Context) (*home.Forecast, error) {
	// The service's cells are 13 km wide, so it need not know the home more exactly than about 1 km.
	place := d.options.Place
	where := strconv.FormatFloat(place.Latitude, 'f', 2, 64) + "," + strconv.FormatFloat(place.Longitude, 'f', 2, 64)
	var a answer
	_, err := login.Call{
		Address: "https://api.pirateweather.net/forecast/" + url.PathEscape(d.options.Key) + "/" + where,
		Query:   url.Values{"units": {"si"}, "exclude": {"minutely,alerts"}},
		Hide:    []string{d.options.Key},
		Means:   map[int]error{http.StatusUnauthorized: home.ErrWrongKey, http.StatusForbidden: home.ErrWrongKey},
	}.Do(ctx, d.options.HTTP, &a)
	if err != nil {
		return nil, err
	}
	return d.forecast(a)
}

func (d *driver) forecast(a answer) (*home.Forecast, error) {
	if a.Currently.Time == 0 || !known(a.Currently.Temperature) {
		return nil, errors.New("the forecast has no present weather")
	}
	zone := d.options.Place.Zone
	now := time.Unix(a.Currently.Time, 0).In(zone)
	f := &home.Forecast{At: now, Temperature: *a.Currently.Temperature}
	f.Sky, f.Word = d.sky(a.Currently.Icon, a.Currently.CloudCover)
	for _, h := range a.Hourly.Data {
		if at := time.Unix(h.Time, 0).In(zone); known(h.PrecipProbability) && at.Add(time.Hour).After(now) {
			f.Hours = append(f.Hours, home.Hour{At: at, Rain: *h.PrecipProbability})
		}
	}
	today := home.Midnight(now, zone, 0)
	for _, day := range a.Daily.Data {
		// Noon keeps the date right even when the service's midnight is not exactly the home's.
		date := home.Midnight(time.Unix(day.Time, 0).Add(12*time.Hour), zone, 0)
		if date.Before(today) || !known(day.TemperatureHigh) || !known(day.TemperatureLow) || !known(day.PrecipProbability) {
			continue
		}
		// These are the day's high and the low of the night after it, which can be the warmer one when the weather turns.
		high, low := *day.TemperatureHigh, *day.TemperatureLow
		f.Days = append(f.Days, home.Day{Date: date, Low: min(low, high), High: max(low, high), Rain: *day.PrecipProbability})
	}
	if len(f.Hours) == 0 || len(f.Days) == 0 {
		return nil, errors.New("the forecast has no hours or no days")
	}
	return f, nil
}

// sky turns the service's icon into a look, and into a word where the look alone says too little.
func (d *driver) sky(icon string, cloud *float64) (look.Sky, string) {
	switch strings.TrimSuffix(strings.TrimSuffix(icon, "-day"), "-night") {
	case "clear":
		return look.Clear, ""
	case "partly-cloudy":
		return look.Partly, ""
	case "cloudy":
		return look.Cloud, ""
	case "rain":
		return look.Rain, ""
	case "fog":
		return look.Fog, ""
	case "snow":
		return look.Rain, "Snow"
	case "sleet":
		return look.Rain, "Sleet"
	case "hail":
		return look.Rain, "Hail"
	case "thunderstorm":
		return look.Rain, "Storm"
	case "wind":
		// This icon hides the clouds, so they are told apart by the limits the service documents for its own icons.
		switch {
		case !known(cloud) || *cloud > 0.875:
			return look.Cloud, "Wind"
		case *cloud > 0.375:
			return look.Partly, "Wind"
		}
		return look.Clear, "Wind"
	}
	if icon != d.unknown {
		d.unknown = icon
		d.options.Log.Warn("unknown weather is shown as cloudy", "icon", icon)
	}
	return look.Cloud, ""
}
