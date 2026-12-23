package view

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/saanuregh/hearth/internal/home"
)

// ArtID is the name under which the server hands out a picture, so that no screen asks an outside service for it.
func ArtID(address string) string {
	if address == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:12])
}

func (b *builder) music() *Music {
	t := b.s.Thing(b.screen.Music)
	if t == nil {
		return nil
	}
	m := &Music{ID: t.ID, Service: t.Kind.Title, Account: t.Kind.Account, State: MusicUnknown}
	media := t.State.Media
	switch {
	case b.signedOut(t):
		m.State = MusicSignedOut
		return m
	case !t.Known || media == nil || t.Condition == home.Silent:
		return m
	}
	for _, d := range media.Devices {
		m.Devices = append(m.Devices, Device{ID: d.ID, Name: d.Name, On: d.Active})
	}
	if !t.FailedAt.IsZero() {
		m.Warn = t.Kind.Title + " did not take it"
	}
	if media.Title == "" {
		m.State = MusicIdle
		return m
	}
	m.State = MusicPlaying
	m.Title, m.Text, m.Album = media.Title, media.Artist, media.Album
	if m.Text == "" { // a podcast has a show instead of an artist
		m.Text, m.Album = m.Album, ""
	}
	m.Art = ArtID(media.Art)
	m.Playing, m.Fixed = media.Playing, media.Fixed
	m.Position, m.Length, m.At = media.Position, media.Length, media.At
	if !media.Fixed {
		m.Volume = media.Volume
	}
	return m
}
