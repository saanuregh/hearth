package history

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/disk"
	"github.com/saanuregh/hearth/internal/home"
)

// A packed day is a gzip file of several members: first one with the contents as JSON behind a "#", then one for each fact,
// so that one fact is read alone. `zcat` prints all of it.

// contents tells where the facts stand.
type contents struct {
	Begin int64           `json:"begin"`
	End   int64           `json:"end"`  // the last moment that is known
	Logs  []mark          `json:"logs"` // what was packed, so that a log that a crash left behind is not taken twice
	Facts map[string]part `json:"facts"`
}

type mark struct {
	Size int    `json:"size"`
	Sum  uint32 `json:"sum"`
}

func markOf(text []byte) mark { return mark{len(text), crc32.ChecksumIEEE(text)} }

type part struct {
	At   int64      `json:"at"` // after the contents
	Size int64      `json:"size"`
	Day  home.Piece `json:"day"`
}

const (
	heading   = "# contents "
	mostOfDay = 1 << 30 // no fact is ever that large
	atOnce    = 16      // facts that are packed from one look at the text, which bounds the memory of a large home
)

// member adds a text to a gzip file.
func member(out *bytes.Buffer, z *gzip.Writer, text []byte) error {
	z.Reset(out)
	_, err := z.Write(text)
	return errors.Join(err, z.Close())
}

// writePacked packs the text of a day, replacing the file that is there.
func (s *Store) writePacked(level int, day string, text []byte, logs []mark) error {
	midnight := s.start(day)
	next := s.nextMidnight(midnight)
	all := readLog(text, func(string) bool { return false })
	c := contents{Begin: all.begin(), End: all.end(), Logs: logs, Facts: map[string]part{}}
	z, err := gzip.NewWriterLevel(nil, level)
	if err != nil {
		return err
	}
	var facts bytes.Buffer
	for names := range slices.Chunk(slices.Sorted(maps.Keys(all.seen)), atOnce) {
		l := readLog(text, func(name string) bool { return slices.Contains(names, name) })
		for _, name := range names {
			at := facts.Len()
			if err := member(&facts, z, l.packed(name, s.zone)); err != nil {
				return err
			}
			points := l.points(name)
			whole := sum(points, home.KindOf(factOf(name)), []int64{midnight, next}, s.sinceOf(day, name, points), next)[0]
			c.Facts[name] = part{int64(at), int64(facts.Len() - at), tidy(whole)}
		}
	}
	head, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := member(&out, z, slices.Concat([]byte(heading), head, []byte{'\n'})); err != nil {
		return err
	}
	return disk.Replace(s.path(day, ".gz"), append(out.Bytes(), facts.Bytes()...))
}

// packedDay is an open packed day.
type packedDay struct {
	contents
	file  *os.File
	start int64 // of the facts
}

// openPacked gives nil for a day that is not packed.
func openPacked(file string) (_ *packedDay, err error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			f.Close()
			err = fmt.Errorf("%s: %w", file, err)
		}
	}()
	in := bufio.NewReader(f) // gzip takes no byte too many from it, so what it has left tells where the facts start
	z, err := gzip.NewReader(in)
	if err != nil {
		return nil, err
	}
	z.Multistream(false)
	text, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	head, ok := bytes.CutPrefix(text, []byte(heading))
	if !ok {
		return nil, errors.New("it is not a packed day")
	}
	p := &packedDay{file: f}
	if err := json.Unmarshal(head, &p.contents); err != nil {
		return nil, fmt.Errorf("its contents: %w", err)
	}
	if p.start, err = f.Seek(0, io.SeekCurrent); err != nil {
		return nil, err
	}
	p.start -= int64(in.Buffered())
	return p, nil
}

func (p *packedDay) close() {
	if p != nil {
		p.file.Close()
	}
}

// lines are all lines of one fact.
func (p *packedDay) lines(name string) ([]byte, error) {
	at := p.Facts[name]
	if at.Size < 0 || at.Size > mostOfDay {
		return nil, fmt.Errorf("%s: the size of %s is wrong", p.file.Name(), name)
	}
	z, err := gzip.NewReader(bufio.NewReader(io.NewSectionReader(p.file, p.start+at.At, at.Size)))
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", p.file.Name(), name, err)
	}
	text, err := io.ReadAll(z)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", p.file.Name(), name, err)
	}
	return text, nil
}

// with is the packed day as a log, for the facts that are wanted, followed by the lines that came later. Without a packed
// day it is only those.
func (p *packedDay) with(later []byte, want func(string) bool, zone *time.Location) ([]byte, error) {
	if p == nil {
		return later, nil
	}
	text := line{p.Begin, own, started}.appendTo(nil, zone)
	for name := range p.Facts {
		if !want(name) {
			continue
		}
		lines, err := p.lines(name)
		if err != nil {
			return nil, err
		}
		text = append(text, lines...)
	}
	return append(line{p.End, own, alive}.appendTo(text, zone), later...), nil
}
