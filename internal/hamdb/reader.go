package hamdb

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"
)

// ReaderRecheck is how often a Reader looks at the file for new answers. The
// Manager asks hamdb.org at most once every MinInterval, so an answer is on
// the display a few seconds after it came.
const ReaderRecheck = 10 * time.Second

// Reader serves lookups from the cache file of a Manager in another process
// (the web app). It only reads the file, never writes it and never uses the
// network, so a callsign that is not cached stays unknown until the web app
// has asked hamdb.org about it. Lookups never wait: the file is read in the
// background, and until it is read (or while the Manager's switch is off)
// every lookup finds nothing. A rewritten file is picked up within
// ReaderRecheck.
type Reader struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	found   map[string]entry // nil: nothing read yet
	mod     time.Time        // modification time of the file found was read from
	size    int64
	checked time.Time
	loading bool
}

// NewReader returns a Reader of the cache file at path. Nothing is read
// until the first lookup, which starts the reading and finds nothing yet.
func NewReader(path string) *Reader {
	return &Reader{path: path, now: time.Now}
}

// Lookup returns the cached answer for call (nothing for one hamdb.org did
// not know, or one whose answer has expired).
func (r *Reader) Lookup(call string) (Info, bool) {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !ValidCall(call) {
		return Info{}, false
	}
	r.mu.Lock()
	e, ok := r.found[call]
	due := !r.loading && r.now().Sub(r.checked) >= ReaderRecheck
	now := r.now()
	r.mu.Unlock()
	if due {
		r.refresh()
	}
	if !ok || now.Sub(time.Unix(e.At, 0)) >= FoundTTL {
		return Info{}, false
	}
	return e.info(), true
}

// refresh stats the file and, when it is new or changed, reads it in a
// goroutine. The stat is one cheap system call every ReaderRecheck.
func (r *Reader) refresh() {
	r.mu.Lock()
	if r.loading {
		r.mu.Unlock()
		return
	}
	r.checked = r.now()
	fi, err := os.Stat(r.path)
	if err != nil {
		r.found = nil // removed: nothing is known
		r.mu.Unlock()
		return
	}
	if r.found != nil && fi.ModTime().Equal(r.mod) && fi.Size() == r.size {
		r.mu.Unlock()
		return
	}
	r.loading = true
	r.mu.Unlock()
	go func() {
		found, err := readFound(r.path)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.loading = false
		if err != nil {
			return // keep what is known; try again at the next check
		}
		r.found, r.mod, r.size = found, fi.ModTime(), fi.Size()
	}()
}

// readFound reads the found answers of a cache file (none while the switch
// is off).
func readFound(path string) (map[string]entry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f fileData
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	found := map[string]entry{}
	if f.Off {
		return found, nil
	}
	for k, e := range f.Entries {
		if e.Found && ValidCall(k) {
			found[strings.ToUpper(k)] = e
		}
	}
	return found, nil
}
