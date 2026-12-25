// Package favfile is the copy of the favorites that the web app writes for the
// native node (a separate process with no access to the database): a YSF radio
// on the hat gets them in its list of rooms, and the status display names the
// target of a call by them.
package favfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

// Names finds the labels of the favorites in a file, for the status display.
// The file is read again when it changed, looked at every few seconds at
// most, so a lookup is cheap enough for every status update.
type Names struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	checked time.Time
	size    int64
	mod     time.Time
	labels  map[[2]string]string
}

// namesCheck is how often Names looks at the file at most.
const namesCheck = 5 * time.Second

// NewNames returns the names of the favorites in the file at path.
func NewNames(path string) *Names { return &Names{path: path, now: time.Now} }

// Name is the label of mode's favorite of target, "" when it is no favorite,
// has no label of its own, or the file is missing or unusable.
func (n *Names) Name(mode, target string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if now := n.now(); n.checked.IsZero() || now.Sub(n.checked) >= namesCheck || now.Before(n.checked) {
		n.checked = now
		n.load()
	}
	return n.labels[nameKey(mode, target)]
}

func (n *Names) load() {
	fi, err := os.Stat(n.path)
	if err != nil {
		n.labels, n.size, n.mod = nil, 0, time.Time{}
		return
	}
	if n.labels != nil && fi.Size() == n.size && fi.ModTime().Equal(n.mod) {
		return
	}
	l, err := Read(n.path)
	n.labels = map[[2]string]string{}
	n.size, n.mod = fi.Size(), fi.ModTime()
	if err != nil {
		return
	}
	for _, f := range l {
		k, label := nameKey(f.Mode, f.Target), strings.TrimSpace(f.Label)
		// A talkgroup can be a favorite on each timeslot: the first label counts.
		if _, dup := n.labels[k]; !dup && label != "" && !strings.EqualFold(label, strings.TrimSpace(f.Target)) {
			n.labels[k] = label
		}
	}
}

// nameKey finds a target however it was typed: "m17-xxx  c" is "M17-XXX C",
// and a number is the same with leading zeros.
func nameKey(mode, target string) [2]string {
	t := strings.ToUpper(strings.Join(strings.Fields(target), " "))
	if s := strings.TrimLeft(t, "0"); s != "" && strings.Trim(s, "0123456789") == "" {
		t = s
	}
	return [2]string{mode, t}
}
