package view_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

var update = flag.Bool("update", false, "write the texts of the screens anew")

// TestScreens compares every text of every situation with testdata. After a wanted change, run it with -update and read the diff.
func TestScreens(t *testing.T) {
	for _, name := range viewtest.Names() {
		w := viewtest.Situation(name)
		got, err := json.MarshalIndent(view.Build(&w.Snapshot, &w.Screen, w.Now), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		path := filepath.Join("testdata", name+".json")
		if *update {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s changed; run the test with -update and read the diff", name)
		}
	}
}
