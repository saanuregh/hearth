package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/view"
)

const (
	picturesKept   = 20
	largestPicture = 5 << 20
	pictureWithin  = 10 * time.Second
)

// The kinds of picture a cover comes in. SVG is not among them, because it can hold scripts.
var pictureKinds = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

// pictures fetches album art, so that no screen contacts an outside service. It only knows addresses the hub had.
type pictures struct {
	client *http.Client

	mu    sync.Mutex
	known []*picture // the newest last
}

type picture struct {
	id, address string

	mu   sync.Mutex // held while it is fetched, so that many screens cause one request
	kind string
	data []byte
}

// issue makes the picture at an address available under its id.
func (p *pictures) issue(address string) {
	if address == "" {
		return
	}
	id := view.ArtID(address)
	p.mu.Lock()
	defer p.mu.Unlock()
	if n := len(p.known); n > 0 && p.known[n-1].id == id {
		return
	}
	art := &picture{id: id, address: address}
	if i := slices.IndexFunc(p.known, func(k *picture) bool { return k.id == id }); i >= 0 {
		art = p.known[i]
		p.known = slices.Delete(p.known, i, i+1)
	}
	p.known = append(p.known, art)
	p.known = slices.Delete(p.known, 0, max(0, len(p.known)-picturesKept))
}

func (p *pictures) find(id string) *picture {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.IndexFunc(p.known, func(k *picture) bool { return k.id == id }); i >= 0 {
		return p.known[i]
	}
	return nil
}

// load fetches the picture unless it is here. After a failure the next request tries again.
func (p *picture) load(ctx context.Context, client *http.Client) (kind string, data []byte, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data == nil {
		// Others may wait for the same picture, so it does not end with the one who asked first.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pictureWithin)
		defer cancel()
		if p.kind, p.data, err = fetch(ctx, client, p.address); err != nil {
			return "", nil, err
		}
	}
	return p.kind, p.data, nil
}

func fetch(ctx context.Context, client *http.Client, address string) (kind string, data []byte, err error) {
	if u, err := url.Parse(address); err != nil || u.Scheme != "https" {
		return "", nil, errors.New("its address is not https")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", nil, err
	}
	got, err := client.Do(r)
	if err != nil {
		return "", nil, err
	}
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("the service answers %s", got.Status)
	}
	kind, _, err = mime.ParseMediaType(got.Header.Get("Content-Type"))
	if err != nil || !slices.Contains(pictureKinds, kind) {
		return "", nil, fmt.Errorf("%q is not a picture", got.Header.Get("Content-Type"))
	}
	data, err = io.ReadAll(io.LimitReader(got.Body, largestPicture+1))
	switch {
	case err != nil:
		return "", nil, err
	case len(data) > largestPicture:
		return "", nil, fmt.Errorf("it is larger than %d bytes", largestPicture)
	case len(data) == 0:
		return "", nil, errors.New("it is empty")
	}
	return kind, data, nil
}

func (s *Server) picture(w http.ResponseWriter, r *http.Request) {
	art := s.art.find(r.PathValue("id"))
	if art == nil {
		refuse(w, http.StatusNotFound, "there is no such picture")
		return
	}
	kind, data, err := art.load(r.Context(), s.art.client)
	if err != nil {
		s.Log.Warn("album art could not be fetched", "error", err)
		refuse(w, http.StatusBadGateway, "the picture could not be fetched")
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "private, max-age=31536000, immutable") // the id is made from the address
	w.Write(data)
}
