package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed all:app
var embedded embed.FS

const (
	pageFile   = "index.html"
	workerFile = "sw.js"
	startFile  = "start.js"
	loaderFile = "wasm_exec.js"
	wasmName   = "hearth.wasm" // what the packed files are served as
	buildMark  = "__BUILD__"
	background = "#0b0a0e"
)

// packings are the formats scripts/pack.sh makes, smallest first. Every full build has gzip, which is also what Go can unpack.
var packings = []struct{ encoding, file string }{
	{"br", wasmName + ".br"},
	{"zstd", wasmName + ".zst"},
	{"gzip", wasmName + ".gz"},
}

// web is the web app: its page and icons are always there, its program only in a full build.
type web struct {
	build  string // changes with every file
	files  map[string][]byte
	packed map[string]*io.SectionReader // by encoding; read from the program's own file, so they take no memory
}

func embeddedApp() (*web, error) {
	files, err := fs.Sub(embedded, "app")
	if err != nil {
		return nil, err
	}
	return newWeb(files)
}

func newWeb(files fs.FS) (*web, error) {
	a := &web{files: map[string][]byte{}, packed: map[string]*io.SectionReader{}}
	hash := sha256.New()
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || isPacked(name) {
			return err
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		a.files[name] = data
		fmt.Fprintf(hash, "%s %d\n", name, len(data))
		hash.Write(data)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the files of the web app: %w", err)
	}
	for _, p := range packings {
		packed, err := openPacked(files, p.file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("the packed web app: %w", err)
		}
		a.packed[p.encoding] = packed
		fmt.Fprintf(hash, "%s %d\n", p.file, packed.Size())
		if p.encoding == "gzip" { // the others hold the same program
			if _, err := io.Copy(hash, whole(packed)); err != nil {
				return nil, fmt.Errorf("%s: %w", p.file, err)
			}
		}
	}
	a.build = hex.EncodeToString(hash.Sum(nil)[:6])
	for _, name := range []string{pageFile, workerFile} {
		if data, ok := a.files[name]; ok {
			a.files[name] = bytes.ReplaceAll(data, []byte(buildMark), []byte(a.build))
		}
	}
	return a, nil
}

func isPacked(name string) bool { return strings.HasPrefix(name, wasmName+".") }

func openPacked(files fs.FS, name string) (*io.SectionReader, error) {
	f, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	at, ok := f.(io.ReaderAt)
	if !ok {
		return nil, fmt.Errorf("%s cannot be read in parts", name)
	}
	return io.NewSectionReader(at, 0, info.Size()), nil
}

// whole reads the same bytes from the start, so that every client has a place of its own in them.
func whole(packed *io.SectionReader) *io.SectionReader {
	return io.NewSectionReader(packed, 0, packed.Size())
}

func (a *web) complete() bool { return a.packed["gzip"] != nil && a.files[loaderFile] != nil }

func (a *web) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = pageFile
	}
	w.Header().Set("Cache-Control", "no-cache")
	if named := name == wasmName || name == loaderFile || name == startFile; named && r.URL.Query().Get("v") == a.build {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	switch {
	case name == pageFile && !a.complete():
		notBuilt(w)
	case name == wasmName && a.complete():
		a.program(w, r)
	case a.files[name] == nil:
		w.Header().Del("Cache-Control")
		http.NotFound(w, r)
	default:
		w.Header().Set("ETag", strconv.Quote(a.build))
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(a.files[name]))
	}
}

// program sends the smallest packed file the client can unpack, as it is; only a client that can unpack none makes the server
// work.
func (a *web) program(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/wasm")
	h.Set("Vary", "Accept-Encoding")
	for _, p := range packings {
		packed := a.packed[p.encoding]
		if packed == nil || !takes(r.Header.Get("Accept-Encoding"), p.encoding) {
			continue
		}
		h.Set("Content-Encoding", p.encoding)
		h.Set("ETag", strconv.Quote(a.build+"-"+p.encoding))
		http.ServeContent(w, r, wasmName, time.Time{}, whole(packed))
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	program, err := gzip.NewReader(whole(a.packed["gzip"]))
	if err != nil {
		panic(fmt.Errorf("the packed web app: %w", err)) // the build made it; net/http logs it and ends this one request
	}
	if _, err := io.Copy(w, program); err != nil {
		panic(http.ErrAbortHandler) // so that the client does not take the part for the whole
	}
}

func takes(accept, encoding string) bool {
	for part := range strings.SplitSeq(accept, ",") {
		name, weight, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), encoding) {
			continue
		}
		q, given := strings.CutPrefix(strings.TrimSpace(weight), "q=")
		v, err := strconv.ParseFloat(q, 64)
		return !given || err == nil && v > 0
	}
	return false
}

// notBuilt is not a success, or the service worker of an earlier build would keep this page instead of the app.
func notBuilt(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>Hearth</title>
<body style="background:%s;color:#eee;font:18px/1.5 sans-serif;margin:3rem auto;max-width:32rem;padding:0 1rem">
<h1>Hearth runs</h1>
<p>The web app is not part of this build. Run <code>make</code> in Hearth's folder and start the program it makes.</p>
`, background)
}

// app serves the files of the web app. The page does at once what its address asks for, so a mood in it counts only when it
// comes from the app, or from no page at all: the menu of its icon or the address bar. That Android's launcher sends "none"
// for that menu is an assumption nobody has checked on a device.
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	from := r.Header.Get("Sec-Fetch-Site")
	if r.URL.Query().Has("mood") && from != "none" && from != "same-origin" {
		w.Header().Set("Cache-Control", "no-store")
		screen, _ := s.screenOf(r)
		redirect(w, http.StatusSeeOther, onScreen(screen, "", ""))
		return
	}
	if r.URL.Path == "/"+wasmName {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(programWithin)); err != nil {
			s.Log.Warn("a slow device may not get the whole app", "error", err)
		}
	}
	s.web.ServeHTTP(w, r)
}

type icon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

func appIcon(size int) icon {
	return icon{fmt.Sprintf("/icon-%d.png", size), fmt.Sprintf("%dx%d", size, size), "image/png", "any maskable"}
}

type shortcut struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// manifest lets a device install the app, with the moods in the menu of its icon. Each screen is an app of its own, which
// keeps its address.
func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	screen, newest := s.screenOf(r)
	if newest == nil {
		noScreen(w)
		return
	}
	v, name, short := newest.Load().view, "Hearth", "Hearth"
	for _, link := range v.Screens {
		if link.On && screen != "" {
			name, short = "Hearth, "+link.Name, link.Name
		}
	}
	display := "standalone"
	if v.Kiosk {
		display = "fullscreen"
	}
	shortcuts := []shortcut{}
	for _, m := range v.Moods {
		shortcuts = append(shortcuts, shortcut{m.Name, onScreen(screen, "mood", m.ID)})
	}
	data, err := json.Marshal(map[string]any{
		"name": name, "short_name": short, "id": onScreen(screen, "", ""), "start_url": onScreen(screen, "", ""), "scope": "/", "display": display,
		"background_color": background, "theme_color": background,
		"icons":     []icon{appIcon(192), appIcon(512)},
		"shortcuts": shortcuts,
	})
	if err != nil {
		panic(err) // nothing in it can fail
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}
