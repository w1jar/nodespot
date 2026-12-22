// Package favfile is the copy of the favorites that the web app writes for the
// native node (a separate process with no access to the database): a YSF radio
// on the hat gets them in its list of rooms.
package favfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// FileName is the file's name in the web app's data directory.
const FileName = "favorites.json"

// maxFile is far more than the store's limit of favorites takes.
const maxFile = 4 << 20

// Favorite is one saved target of a mode.
type Favorite struct {
	Mode   string `json:"mode"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
}

// Write replaces the file at path. Any user may read it: the node runs as its
// own.
func Write(path string, l []Favorite) error {
	if l == nil {
		l = []Favorite{}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // nothing is there after the rename
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read reads the file at path.
func Read(path string) ([]Favorite, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxFile {
		return nil, fmt.Errorf("%s is not a favorites file", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l []Favorite
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}
