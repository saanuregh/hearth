package fake

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Forecast is the weather that the fake tells.
type Forecast struct {
	// Icon is one of the service's names, such as "rain", "snow" or "cloudy". "clear" and "partly-cloudy" get their
	// "-day" or "-night" from the clock.
	Icon        string
	Cloud       float64   // 0 to 1
	Temperature float64   // Celsius
	Chances     []float64 // of rain, 0 to 1, by hour from the current one; the last one holds for the hours after it
	Days        []Day     // from today; the last one holds for the days after it
}

// Day is one day of the forecast.
type Day struct {
	Low, High float64 // Celsius
	Rain      float64 // 0 to 1
}

func defaultForecast() Forecast {
	return Forecast{
		Icon: "clear", Cloud: 0.1, Temperature: 21, Chances: []float64{0},
		Days: []Day{{17, 26, 0}, {16, 25, 0.05}, {17, 24, 0.2}, {15, 23, 0.6}, {16, 25, 0.1}, {17, 26, 0}, {18, 27, 0}, {17, 26, 0}},
	}
}

// SetForecast changes the weather.
func (s *Services) SetForecast(f Forecast) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forecast = f
}

// Forecast is the present weather, to change a part of it.
func (s *Services) Forecast() Forecast {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.forecast
	f.Chances, f.Days = slices.Clone(f.Chances), slices.Clone(f.Days)
	return f
}

func (s *Services) answerWeather(r request) *http.Response {
	parts := r.parts()
	if len(parts) < 2 || parts[0] != "forecast" {
		return apiError(PirateWeather, http.StatusNotFound, "", "Not Found")
	}
	if key := unescape(parts[1]); key == "" || key == WrongKey {
		return apiError(PirateWeather, http.StatusUnauthorized, "", "Invalid authentication credentials")
	}
	if len(parts) < 3 {
		return apiError(PirateWeather, http.StatusNotFound, "", "Not Found")
	}
	place := strings.Split(parts[2], ",")
	if len(place) != 2 {
		return apiError(PirateWeather, http.StatusBadRequest, "", "Invalid Location Specification")
	}
	for i, most := range []float64{90, 360} {
		if v, err := strconv.ParseFloat(place[i], 64); err != nil || v < -most || v > most {
			return apiError(PirateWeather, http.StatusBadRequest, "", "Invalid Location Specification")
		}
	}
	if r.query.Get("units") != "si" {
		return apiError(PirateWeather, http.StatusBadRequest, "", "The fake knows units=si only")
	}
	return reply(http.StatusOK, s.forecastJSON(place, strings.Split(r.query.Get("exclude"), ",")))
}

func at[T any](list []T, i int) (v T) {
	if len(list) == 0 {
		return v
	}
	return list[min(i, len(list)-1)]
}

func (s *Services) forecastJSON(place, exclude []string) object {
	f, now := s.forecast, s.now()
	icon := func(t time.Time) string {
		if f.Icon != "clear" && f.Icon != "partly-cloudy" {
			return f.Icon
		}
		if t.Hour() < 6 || t.Hour() >= 18 {
			return f.Icon + "-night"
		}
		return f.Icon + "-day"
	}
	point := func(t time.Time, chance float64) object {
		return object{
			"time": t.Unix(), "icon": icon(t), "summary": f.Icon, "temperature": f.Temperature, "cloudCover": f.Cloud,
			"precipProbability": chance, "precipIntensity": 0, "precipType": "none", "humidity": 0.5, "windSpeed": 2,
		}
	}
	hour := now.Truncate(time.Hour)
	var hours, minutes, days []object
	for i := range 48 {
		hours = append(hours, point(hour.Add(time.Duration(i)*time.Hour), at(f.Chances, i)))
	}
	for i := range 61 {
		minutes = append(minutes, object{"time": now.Truncate(time.Minute).Add(time.Duration(i) * time.Minute).Unix(), "precipProbability": at(f.Chances, 0)})
	}
	for i := range 8 {
		d := at(f.Days, i)
		midnight := time.Date(now.Year(), now.Month(), now.Day()+i, 0, 0, 0, 0, now.Location())
		days = append(days, object{
			"time": midnight.Unix(), "icon": icon(midnight.Add(12 * time.Hour)), "summary": f.Icon, "precipProbability": d.Rain,
			"temperatureHigh": d.High, "temperatureLow": d.Low, "temperatureMax": d.High, "temperatureMin": d.Low,
		})
	}
	latitude, _ := strconv.ParseFloat(place[0], 64)
	longitude, _ := strconv.ParseFloat(place[1], 64)
	_, offset := now.Zone()
	out := object{
		"latitude": latitude, "longitude": longitude, "timezone": now.Location().String(), "offset": float64(offset) / 3600,
		"currently": point(now, at(f.Chances, 0)), "minutely": object{"data": minutes}, "hourly": object{"data": hours},
		"daily": object{"data": days}, "alerts": []object{}, "flags": object{"units": "si"},
	}
	for _, block := range exclude {
		delete(out, block)
	}
	return out
}
