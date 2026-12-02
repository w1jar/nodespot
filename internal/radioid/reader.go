package radioid

import (
	"os"
	"sync"
	"time"
)

// recheck is how often a Reader looks at the file for a newer list.
const recheck = time.Minute

// Reader serves lookups from a user.csv that another process (the web app's
// Manager) downloads and replaces. It only reads the file, never writes it
// and never uses the network. Lookups never wait: the index is built in the
// background, and until it is ready (or when there is no file) every lookup
// finds nothing. A replaced file is picked up within a minute or so.
type Reader struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	idx     *Index
	mod     time.Time // modification time of the file idx was built from
	size    int64
	checked time.Time
	loading bool
}

// NewReader returns a Reader of the list at path. Nothing is read until the
// first lookup, so a node without a display never indexes the list; that
// first lookup starts the indexing and finds nothing yet.
func NewReader(path string) *Reader {
	return &Reader{path: path, now: time.Now}
}

// index returns the current index (nil when none is loaded), starting a
// background reload when the file has changed since it was last looked at.
func (r *Reader) index() *Index {
	r.mu.Lock()
	idx := r.idx
	due := !r.loading && r.now().Sub(r.checked) >= recheck
	r.mu.Unlock()
	if due {
		r.refresh()
	}
	return idx
}

// refresh stats the file and, when it is new or changed, rebuilds the index
// in a goroutine. The stat is one cheap system call, once a minute.
func (r *Reader) refresh() {
	r.mu.Lock()
	if r.loading {
		r.mu.Unlock()
		return
	}
	r.checked = r.now()
	fi, err := os.Stat(r.path)
	if err != nil || (r.idx != nil && fi.ModTime().Equal(r.mod) && fi.Size() == r.size) {
		r.mu.Unlock()
		return
	}
	r.loading = true
	r.mu.Unlock()
	go func() {
		idx, err := BuildIndex(r.path)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.loading = false
		if err != nil {
			return // keep the list in use; try again at the next check
		}
		// The replaced index is left to the garbage collector, which closes
		// its file: a lookup may still be reading it.
		r.idx, r.mod, r.size = idx, fi.ModTime(), fi.Size()
	}()
}

// Ready reports whether a list is loaded.
func (r *Reader) Ready() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.idx != nil
}

// ByID looks a DMR ID up.
func (r *Reader) ByID(id uint32) (User, bool) { return r.index().ByID(id) }

// ByCallsign looks a callsign up.
func (r *Reader) ByCallsign(call string) (User, bool) { return r.index().ByCallsign(call) }
