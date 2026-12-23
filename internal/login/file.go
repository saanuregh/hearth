package login

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/saanuregh/hearth/internal/disk"
)

const version = 1

type logins struct {
	Version  int              `json:"version"`
	Accounts map[string]saved `json:"accounts"`
}

// saved is one account on the disk. It stays, without the token, after the sign-in ended.
type saved struct {
	Refresh  string    `json:"refresh,omitempty"`
	SignedIn time.Time `json:"signedIn"`
}

func load(file string, log *slog.Logger) (map[string]saved, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]saved{}, nil
	}
	var in logins
	if err == nil {
		err = json.Unmarshal(data, &in)
	}
	if err == nil && in.Version != version {
		err = fmt.Errorf("it has version %d, and this Hearth knows version %d", in.Version, version)
	}
	if err == nil {
		if in.Accounts == nil {
			in.Accounts = map[string]saved{}
		}
		return in.Accounts, nil
	}
	aside, moved := keepAside(file)
	if moved != nil {
		return nil, fmt.Errorf("the saved sign-ins cannot be read (%w) and not be kept aside: %w", err, moved)
	}
	log.Error("the saved sign-ins cannot be read; sign in again", "error", err, "kept", aside)
	return map[string]saved{}, nil
}

func keepAside(file string) (string, error) {
	for i := 1; ; i++ {
		aside := file + ".unreadable-" + strconv.Itoa(i)
		// A link, unlike a rename, never replaces a file that is already there.
		err := os.Link(file, aside)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return aside, os.Remove(file)
	}
}

// save writes all sign-ins. The caller holds l.mu.
func (l *Logins) save() error {
	data, err := json.MarshalIndent(logins{version, l.saved}, "", "  ")
	if err != nil {
		return err
	}
	if err := disk.Replace(l.file, append(data, '\n')); err != nil {
		return fmt.Errorf("saving the sign-ins: %w", err)
	}
	return nil
}
