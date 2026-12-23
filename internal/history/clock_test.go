package history

import (
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// An earlier run had a clock that was days ahead, and so has this one until it is corrected.
func TestSavingGoesOnAfterAClockThatWasAhead(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-26 12:00:00")
	r.record("air.temperature", "30.5")
	r.pass(10 * time.Minute)
	r.close()
	r.record("air.temperature", "30.5")
	r.pass(10 * time.Minute)
	r.set("2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(time.Hour)
	r.close()
	r.wants("air.temperature", map[string]string{"2026-12-23 12:30:00": "20.5", "2026-12-23 12:59:00": "20.5"})
}

// A stop while the clock is behind keeps what is right, and says what it costs.
func TestStopWithTheClockBehind(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(30 * time.Minute)
	r.close()
	r.set("2026-12-23 12:26:00")
	r.record("air.temperature", "9.5")
	r.pass(5 * time.Minute) // past the last line, but it began before
	r.close()
	r.set("2026-12-23 13:00:00")
	r.record("air.temperature", "21.5")
	r.pass(5 * time.Minute)
	r.wants("air.temperature", map[string]string{"2026-12-23 12:28:00": "20.5", "2026-12-23 13:01:00": "21.5"})
	if !strings.Contains(r.log.String(), "the last minutes are not saved") {
		t.Error("nobody hears that minutes are lost")
	}
}

// In a home where nothing changes the present is known all the same.
func TestQuietHome(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("pc.energy", "1")
	r.record("lamp.on", "1")
	r.pass(20 * time.Minute)
	for range 4 {
		r.now = r.now.Add(time.Minute)
		r.Tick(r.now)
	}
	if c := r.chart("pc", "energy", home.SpanMonth); c.Whole.Gap {
		t.Error("the present is said to be missing")
	}
	if c := r.chart("lamp", "on", home.SpanDay); !c.Lit[len(c.Lit)-1].To.Equal(r.now) {
		t.Errorf("the lamp is known until %v, not %v", c.Lit[len(c.Lit)-1].To, r.now)
	}
}

func TestClockSetOverMidnightBeforeTheFirstSave(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("lamp.on", "1")
	r.now = r.now.Add(3 * time.Minute)
	r.Tick(r.now)
	r.mu.Lock()
	r.shift(12*3600 - 60) // the start moves to 23:59, and now to 00:02
	r.mu.Unlock()
	r.set("2026-12-24 00:02:30")
	r.pass(12 * time.Hour)
	r.wants("lamp.on", map[string]string{"2026-12-24 00:10:00": "1", "2026-12-24 12:00:00": "1"})
}

// A start at midnight itself says nothing about the day before.
func TestStartAtMidnight(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(30 * time.Minute)
	r.crash()
	r.set("2026-12-24 00:00:00")
	r.record("air.temperature", "21.5")
	r.save()
	r.wants("air.temperature", map[string]string{"2026-12-23 12:20:00": "20.5", "2026-12-23 20:00:00": ""})
}
