package view

import (
	"math"
	"time"
)

func sinDeg(d float64) float64 { return math.Sin(d * math.Pi / 180) }
func cosDeg(d float64) float64 { return math.Cos(d * math.Pi / 180) }

// daysSince2000 counts days from noon of 1 January 2000, the origin of the formulas below.
func daysSince2000(t time.Time) float64 { return float64(t.Unix())/86400 + 2440587.5 - 2451545 }

// night reports whether the sun is below the horizon, to about a minute
// (Astronomical Almanac, low precision position of the sun).
func night(latitude, longitude float64, t time.Time) bool {
	d := daysSince2000(t)
	anomaly := 357.529 + 0.98560028*d
	sun := 280.459 + 0.98564736*d + 1.915*sinDeg(anomaly) + 0.020*sinDeg(2*anomaly)
	tilt := 23.439 - 0.00000036*d
	declination := math.Asin(sinDeg(tilt) * sinDeg(sun))
	ascension := math.Atan2(cosDeg(tilt)*sinDeg(sun), cosDeg(sun)) * 180 / math.Pi
	hour := math.Mod(18.697374558+24.06570982441908*d, 24)*15 + longitude - ascension
	height := sinDeg(latitude)*math.Sin(declination) + cosDeg(latitude)*math.Cos(declination)*cosDeg(hour)
	return height < sinDeg(-0.833) // the upper edge of the sun, seen through the air
}

// moon gives the lit part of the moon, and whether it shrinks (Meeus, Astronomical Algorithms, chapter 48).
func moon(t time.Time) (lit float64, waning bool) {
	c := daysSince2000(t) / 36525
	elongation := 297.8501921 + 445267.1114034*c
	sun := 357.5291092 + 35999.0502909*c
	own := 134.9633964 + 477198.8675055*c
	angle := 180 - elongation - 6.289*sinDeg(own) + 2.1*sinDeg(sun) - 1.274*sinDeg(2*elongation-own) -
		0.658*sinDeg(2*elongation) - 0.214*sinDeg(2*own) - 0.11*sinDeg(elongation)
	return (1 + cosDeg(angle)) / 2, sinDeg(angle) < 0
}
