package history

import (
	"cmp"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Invented is a value that a fact took at a moment.
type Invented struct {
	At          time.Time
	Name, Value string
}

// Invent writes whole days as if Hearth had recorded them until a moment, for the demo. The values of a day need no order.
func Invent(folder string, days []time.Time, until time.Time, of func(day time.Time) []Invented) error {
	for _, day := range days {
		s := &Store{folder: filepath.Join(folder, version), zone: day.Location()}
		if err := s.invent(day.Format(time.DateOnly), until.Unix(), of(day)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) invent(day string, until int64, values []Invented) error {
	midnight := s.start(day)
	s.first = midnight
	next := s.nextMidnight(midnight)
	slices.SortStableFunc(values, func(a, b Invented) int { return cmp.Compare(a.At.Unix(), b.At.Unix()) })
	text := line{midnight, own, started}.appendTo(nil, s.zone)
	for _, v := range values {
		text = line{v.At.Unix(), v.Name, v.Value}.appendTo(text, s.zone)
	}
	text = line{min(next, until), own, alive}.appendTo(text, s.zone)
	log := s.path(day, ".log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return err
	}
	if until < next {
		return os.WriteFile(log, text, 0o600)
	}
	return s.writePacked(gzip.BestSpeed, day, text, []mark{markOf(text)})
}
