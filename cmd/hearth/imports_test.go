package main

import (
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/saanuregh/hearth/"

// tree is the package at the top of a driver and its helpers, such as "internal/tuya".
func tree(name string) string {
	parts := strings.SplitN(name, "/", 3)
	return strings.Join(parts[:min(2, len(parts))], "/")
}

// TestImports keeps the parts apart. A package that is not named here, such as a new driver, may use home, login, look
// and everything below its own top package.
func TestImports(t *testing.T) {
	may := map[string][]string{
		"internal/look":            {},
		"internal/disk":            {},
		"internal/home":            {"internal/look"},
		"internal/home/drivertest": {"internal/home"},
		"internal/config":          {"internal/home", "internal/look"},
		"internal/history":         {"internal/disk", "internal/home"},
		"internal/hub":             {"internal/history", "internal/home", "internal/config", "internal/look"},
		"internal/view":            {"internal/home", "internal/look"},
		"internal/login":           {"internal/disk", "internal/home"},
		"internal/fake":            {},
		"internal/server":          {"internal/home", "internal/hub", "internal/view", "internal/login"},
		"internal/ui":              {"internal/home", "internal/view", "internal/look"},
		"internal/client":          {"internal/home", "internal/view", "internal/ui"},
		"cmd/hearth-web":           {"internal/client", "internal/ui"},
	}
	others := []string{"internal/home", "internal/login", "internal/look"}
	screens := []string{"internal/ui", "internal/client", "cmd/hearth-web"}

	list := exec.Command("go", "list", "-e", "-json=ImportPath,Imports", module+"...")
	out, err := list.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := list.Start(); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for in := json.NewDecoder(out); ; {
		var p struct {
			ImportPath string
			Imports    []string
		}
		if err := in.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		seen++
		name := strings.TrimPrefix(p.ImportPath, module)
		allowed, named := may[name]
		if !named {
			allowed = others
		}
		for _, path := range p.Imports {
			if strings.HasPrefix(path, "github.com/egoist/mygo") && !slices.Contains(screens, name) {
				t.Errorf("%s imports %s, which belongs to the screens", name, path)
			}
			part, ours := strings.CutPrefix(path, module)
			if !ours || name == "cmd/hearth" || !named && tree(part) == tree(name) {
				continue
			}
			if !slices.Contains(allowed, part) {
				t.Errorf("%s imports %s, which it may not", name, part)
			}
		}
	}
	if err := list.Wait(); err != nil {
		t.Fatal(err)
	}
	if seen < 5 {
		t.Errorf("go list named only %d packages", seen)
	}
}
