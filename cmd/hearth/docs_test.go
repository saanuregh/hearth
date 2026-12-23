package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/config"
)

const anyHome = "[home]\ntimezone = \"Europe/Berlin\"\nlocation = [52.52, 13.40]\n"

// TestDocsConfigIsValid checks every block of TOML in the docs. A block without [home] gets one.
func TestDocsConfigIsValid(t *testing.T) {
	pages, err := filepath.Glob("../../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```toml( secrets)?\n(.*?)```")
	seen := 0
	for _, page := range append(pages, "../../README.md") {
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range blocks.FindAllStringSubmatch(string(text), -1) {
			seen++
			body := block[2]
			if block[1] != "" {
				if _, err := keyOf(write(t, "secrets.toml", body), "purifier"); err != nil {
					t.Errorf("%s: %v\n%s", page, err, body)
				}
				continue
			}
			if !strings.Contains(body, "[home]") {
				body = anyHome + body
			}
			if c, err := config.Parse([]byte(body), kinds); err != nil {
				t.Errorf("%s: %v\n%s", page, err, body)
			} else if len(c.Warnings) > 0 {
				t.Errorf("%s: %v\n%s", page, c.Warnings, body)
			}
		}
	}
	if seen < 5 {
		t.Errorf("found only %d blocks", seen)
	}
}
