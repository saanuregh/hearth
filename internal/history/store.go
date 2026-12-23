// Package history keeps everything the devices report, for good, in plain text: one file a day, packed when the day is
// over. Nothing is ever thinned out or deleted. It also sums it up for the charts.
package history

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	version   = "history-1" // another format gets another folder, and this one stays
	saveEvery = 5 * time.Minute

	numberEvery = 5       // seconds between two lines of a fact that is not a word or a switch
	step        = 120     // seconds between two calls that say that the clock was set, or that the computer slept
	trustAfter  = 10 * 60 // seconds after which a clock that is behind the last line is believed
	keepWaiting = 86400   // seconds of lines that wait in memory while they cannot be saved
)

// Store is the history of one home. The goroutine of the hub records into it; anyone may read.
type Store struct {
	folder string // "" keeps everything in memory
	zone   *time.Location
	log    *slog.Logger
	lock   *os.File

	saving sync.Mutex // held while files are written

	mu       sync.Mutex
	now      time.Time // of the last call
	last     int64     // the newest moment, which never goes back within a run
	since    int64     // when this run began; its clock is not trusted yet while nothing was saved
	fresh    bool      // nothing of this run was saved
	midnight int64     // the end of today
	facts    map[string]*fact
	held     map[string]bool // the facts whose present value is not written yet
	waiting  []line
	lengths  map[string]int64 // of the logs this run wrote to, by day
	before   int64            // the last moment that an earlier run knew
	first    int64            // the first moment of all; 0 is not yet
	failing  bool
	earlier  struct { // the facts of the last day before one
		day   string
		names map[string]bool
	}
}

// fact is the present value of one name.
type fact struct {
	now     string
	written string
	at      int64 // of the last line
}

// Open continues the history in a folder, which it locks: two Hearths would write into each other's lines.
func Open(folder string, zone *time.Location, log *slog.Logger) (*Store, error) {
	s := &Store{zone: zone, log: log, facts: map[string]*fact{}, held: map[string]bool{}, lengths: map[string]int64{}}
	if folder == "" {
		return s, nil
	}
	s.folder = filepath.Join(folder, version)
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return nil, fmt.Errorf("the history: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(s.folder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the history: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("the history in %s belongs to another Hearth that runs", s.folder)
		}
		return nil, fmt.Errorf("locking the history: %w", err)
	}
	s.lock = lock
	if err := s.look(); err != nil {
		lock.Close()
		return nil, fmt.Errorf("the history: %w", err)
	}
	return s, nil
}

// Read opens the history of a Hearth that may be running, only to export what it saved.
func Read(folder string) (*Store, error) {
	s := &Store{folder: filepath.Join(folder, version), zone: time.UTC, log: slog.New(slog.DiscardHandler)}
	if _, err := os.Stat(s.folder); err != nil {
		return nil, fmt.Errorf("the history: %w", err)
	}
	return s, nil
}

// look finds the first and the last moment of what is there. A day that cannot be read says so when it is asked for.
func (s *Store) look() error {
	days, err := s.days()
	if err != nil {
		return err
	}
	ends := func(day string) (from, to int64) {
		l, err := s.read(day, func(string) bool { return false })
		if err != nil || len(l.runs) == 0 {
			midnight := s.start(day)
			return midnight, midnight
		}
		return l.begin(), l.end()
	}
	if len(days) > 0 {
		s.first, _ = ends(days[0])
		_, s.before = ends(days[len(days)-1])
	}
	return nil
}

// days are the names of all days that have a file.
func (s *Store) days() ([]string, error) {
	if s.folder == "" {
		return nil, nil
	}
	files, err := filepath.Glob(filepath.Join(s.folder, "[0-9][0-9][0-9][0-9]", "*"))
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, f := range files {
		day, kind, _ := strings.Cut(filepath.Base(f), ".")
		if _, err := time.Parse(time.DateOnly, day); err == nil && (kind == "log" || kind == "gz") {
			found[day] = true
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

func (s *Store) path(day, kind string) string { return filepath.Join(s.folder, day[:4], day+kind) }

func (s *Store) day(at int64) string { return time.Unix(at, 0).In(s.zone).Format(time.DateOnly) }

// start is the first moment of a day.
func (s *Store) start(day string) int64 {
	noon, err := time.ParseInLocation(time.DateOnly+" 15", day+" 12", s.zone)
	if err != nil {
		return 0
	}
	return home.Midnight(noon, s.zone, 0).Unix()
}

func (s *Store) nextMidnight(at int64) int64 {
	return home.Midnight(time.Unix(at, 0), s.zone, 1).Unix()
}

// dayOf is the day whose file a line belongs to. The last word of a day has the time of midnight.
func (s *Store) dayOf(l line) string {
	if l.name == own && l.value == alive {
		return s.day(l.at - 1)
	}
	return s.day(l.at)
}

// Record takes the value that a fact has now. "-" is not known. It must be called with each change, and Tick each minute.
func (s *Store) Record(now time.Time, name, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advance(now)
	f := s.facts[name]
	if f == nil {
		if value == unknown {
			return // it was never known
		}
		f = &fact{written: unknown, now: unknown}
		s.facts[name] = f
	}
	f.now = value
	s.write(name, f)
}

// Unknown is the value of a fact that nobody knows.
const Unknown = unknown

// write adds a line when the value is another one than the last line says. A number that changes all the time waits, but
// its last value is never lost.
func (s *Store) write(name string, f *fact) {
	if f.now == f.written {
		delete(s.held, name)
		return
	}
	switch home.KindOf(factOf(name)) {
	case home.KindNumber, home.KindCounter:
		if f.written != unknown && f.now != unknown && s.last-f.at < numberEvery {
			s.held[name] = true
			return
		}
	case home.KindSwitch, home.KindWord:
	}
	f.written, f.at = f.now, s.last
	delete(s.held, name)
	s.waiting = append(s.waiting, line{s.last, name, f.now})
}

// Tick lets time pass. It says when the next value that waits is due; zero is none.
func (s *Store) Tick(now time.Time) (due time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advance(now)
	next := int64(0)
	for name := range s.held {
		if at := s.facts[name].at + numberEvery; next == 0 || at < next {
			next = at
		}
	}
	if next == 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(next-s.last) * time.Second)
}

// advance moves the history to now: over midnight, and over a clock that was set.
func (s *Store) advance(now time.Time) {
	at, before := now.Unix(), s.now
	s.now = now
	if before.IsZero() {
		s.since, s.last, s.fresh = at, at, true
		s.begin()
		return
	}
	passed := at - before.Unix()
	if set := passed - int64(now.Sub(before)/time.Second); s.fresh && (set > step || set < -step) {
		s.shift(set)
	} else if passed > step || passed < -step {
		s.waiting = append(s.waiting, line{s.last, own, alive})
		s.last, s.since = at, at // this clock has to earn its trust again
		s.begin()
	}
	at = max(at, s.last) // the clock may go back a little; the lines do not
	for at >= s.midnight {
		s.last = s.midnight
		s.waiting = append(s.waiting, line{s.last, own, alive})
		s.begin()
	}
	s.last = at
	if len(s.held) > 0 {
		for _, name := range slices.Sorted(maps.Keys(s.held)) {
			s.write(name, s.facts[name])
		}
	}
}

// begin starts a run, or a day, with every value that is known.
func (s *Store) begin() {
	s.midnight = s.nextMidnight(s.last)
	s.waiting = append(s.waiting, line{s.last, own, started})
	clear(s.held)
	for _, name := range slices.Sorted(maps.Keys(s.facts)) {
		if f := s.facts[name]; f.now != unknown {
			f.written, f.at = f.now, s.last
			s.waiting = append(s.waiting, line{s.last, name, f.now})
		} else {
			f.written = unknown
		}
	}
	if s.first == 0 || s.last < s.first {
		s.first = s.last
	}
}

// shift corrects lines that nobody saved yet. A small computer without a clock of its own starts with a wrong time and
// learns the right one a little later. A computer that slept in its first minutes looks the same, because the clock that
// nobody sets stands still meanwhile; its few lines move along too.
func (s *Store) shift(seconds int64) {
	for i := range s.waiting {
		s.waiting[i].at += seconds
	}
	for _, f := range s.facts {
		f.at += seconds
	}
	s.last += seconds
	s.since += seconds
	s.midnight = s.nextMidnight(s.last)
	if s.day(s.waiting[0].at) != s.day(s.last) {
		s.begin() // a midnight now lies between them, and each day begins with every value
	}
	if s.before == 0 { // else the first moment is of an earlier run
		s.first = s.waiting[0].at
	}
}

// Failing reports whether the last try to save did not work.
func (s *Store) Failing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failing
}

// Began is the first moment of the history; zero is not yet.
func (s *Store) Began() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.first == 0 {
		return time.Time{}
	}
	return time.Unix(s.first, 0).In(s.zone)
}

// Run saves every few minutes until ctx ends.
func (s *Store) Run(ctx context.Context) {
	every := time.NewTicker(saveEvery)
	defer every.Stop()
	for {
		select {
		case <-every.C:
			_ = s.Save() // it logs its own failure, and the next one is soon
		case <-ctx.Done():
			return
		}
	}
}

// Release lets another Hearth in without saving anything.
func (s *Store) Release() error {
	if s.lock == nil {
		return nil
	}
	return s.lock.Close()
}

// Close saves what waits and lets another Hearth in. Nothing may be recorded any more.
func (s *Store) Close(now time.Time) error {
	s.Tick(now)
	s.mu.Lock()
	if s.doubtful() {
		s.log.Warn("the clock is behind the history, so the last minutes are not saved")
	}
	s.mu.Unlock()
	return errors.Join(s.Save(), s.Release())
}

// Save appends what waits to the files, and packs the days that are over.
func (s *Store) Save() error {
	if s.folder == "" {
		return nil
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	err := s.save()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		err = fmt.Errorf("saving the history: %w", err)
		if !s.failing {
			s.log.Error("the history is not saved", "reason", err)
		}
	} else if s.failing {
		s.log.Info("the history is saved again")
	}
	s.failing = err != nil
	if s.failing && len(s.waiting) > 0 && s.last-s.waiting[0].at > keepWaiting {
		s.log.Error("a part of the history is lost, because it could not be saved for a day")
		later := slices.IndexFunc(s.waiting[1:], func(l line) bool { return l.name == own && l.value == started })
		s.waiting = slices.Clone(s.waiting[later+1:]) // a midnight at the latest, where every value stands again
	}
	return err
}

// doubtful reports whether lines wait that are older than the last known moment. If this clock is wrong they would cancel
// what is right, so for a while they are only kept.
func (s *Store) doubtful() bool {
	first := s.last
	if len(s.waiting) > 0 {
		first = s.waiting[0].at
	}
	return first < s.before && s.last-s.since < trustAfter
}

func (s *Store) save() error {
	s.mu.Lock()
	if s.now.IsZero() || s.doubtful() {
		s.mu.Unlock()
		return nil
	}
	if s.day(s.last-1) == s.day(s.last) { // at midnight itself it would speak for the day before
		s.waiting = append(s.waiting, line{s.last, own, alive})
	}
	batch, today := slices.Clone(s.waiting), s.day(s.last)
	s.fresh = false
	s.mu.Unlock()

	for len(batch) > 0 {
		day := s.dayOf(batch[0])
		n := 1
		for n < len(batch) && s.dayOf(batch[n]) == day {
			n++
		}
		if err := s.append(day, batch[:n]); err != nil {
			return err
		}
		batch = batch[n:]
	}
	return s.packAll(today)
}

// append writes lines to the log of a day, whole or not at all.
func (s *Store) append(day string, lines []line) (err error) {
	var text []byte
	for _, l := range lines {
		text = l.appendTo(text, s.zone)
	}
	s.mu.Lock()
	length, known := s.lengths[day]
	s.mu.Unlock()
	path := s.path(day, ".log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if !known {
		if length, err = whole(f); err != nil {
			return err
		}
	}
	if err := f.Truncate(length); err != nil { // half a line, of a crash or a full disk
		return err
	}
	_, err = f.WriteAt(text, length)
	if err = errors.Join(err, f.Sync()); err != nil {
		return errors.Join(err, f.Truncate(length))
	}
	if !known {
		if dir, err := os.Open(filepath.Dir(path)); err == nil {
			dir.Sync()
			dir.Close()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lengths[day] = length + int64(len(text))
	s.waiting = slices.Clone(s.waiting[len(lines):])
	return nil
}

// whole is how much of a log ends with a whole line.
func whole(f *os.File) (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	part := make([]byte, 4096)
	for end := info.Size(); end > 0; {
		n := min(end, int64(len(part)))
		if _, err := f.ReadAt(part[:n], end-n); err != nil {
			return 0, err
		}
		if i := bytes.LastIndexByte(part[:n], '\n'); i >= 0 {
			return end - n + int64(i) + 1, nil
		}
		end -= n
	}
	return 0, nil
}

// packAll packs every day before today. The log goes only after the packed day is safe on the disk.
func (s *Store) packAll(today string) error {
	logs, err := filepath.Glob(filepath.Join(s.folder, "[0-9][0-9][0-9][0-9]", "*.log"))
	if err != nil {
		return err
	}
	logs = slices.DeleteFunc(logs, func(path string) bool { return dayOfFile(path) >= today })
	if len(logs) == 0 {
		return nil
	}
	defer debug.FreeOSMemory() // the text of a whole day, for the rest of the day
	var failed []error
	for _, path := range logs {
		if err := s.pack(dayOfFile(path)); err != nil {
			failed = append(failed, fmt.Errorf("packing %s: %w", dayOfFile(path), err))
		}
	}
	return errors.Join(failed...)
}

func dayOfFile(path string) string { return strings.TrimSuffix(filepath.Base(path), ".log") }

func (s *Store) pack(day string) error {
	path := s.path(day, ".log")
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	old, err := openPacked(s.path(day, ".gz"))
	if err != nil {
		return err
	}
	defer old.close()
	marks := []mark{markOf(text)}
	if old != nil {
		if slices.Contains(old.Logs, marks[0]) {
			return s.removeLog(day)
		}
		marks = append(old.Logs, marks...)
	}
	if text, err = old.with(text, func(string) bool { return true }, s.zone); err != nil {
		return err
	}
	if err := s.writePacked(gzip.BestCompression, day, text, marks); err != nil {
		return err
	}
	return s.removeLog(day)
}

func (s *Store) removeLog(day string) error {
	s.mu.Lock()
	delete(s.lengths, day)
	s.mu.Unlock()
	return os.Remove(s.path(day, ".log"))
}
