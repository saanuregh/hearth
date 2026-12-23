// Package disk writes the few files Hearth keeps.
package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Replace leaves either the old file or the whole new one, also after a power cut. Only its owner can read it. Two calls for
// one file must not overlap.
func Replace(file string, data []byte) (err error) {
	next := file + ".new"
	// A crash may have left one, perhaps with other rights.
	if err := os.Remove(next); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(next, file)
	}
	if err != nil {
		os.Remove(next)
		return err
	}
	// The new file is in place from here on. A folder that cannot be synced only makes a power cut riskier.
	if dir, err := os.Open(filepath.Dir(file)); err == nil {
		dir.Sync()
		dir.Close()
	}
	return nil
}
