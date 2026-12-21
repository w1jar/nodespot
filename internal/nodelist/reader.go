package nodelist

import (
	"bufio"
	"os"
	"strings"
	"sync"
	"time"
)

// FileName is the node list the DB keeps in its data directory.
const FileName = "astdb.txt"

// readerRecheck is how often a Reader looks at the file for a newer list.
const readerRecheck = time.Minute

// readerMax bounds the answers a Reader keeps; past it they are all dropped.
const readerMax = 256

// Reader answers lookups of single nodes from the astdb.txt that another
// process (the web app's DB) downloads and replaces. It only reads the
// file, never writes it and never uses the network, and it does not keep
// the list in memory: a node that is not known yet is looked for in the
// file in the background, so the first lookup of a node finds nothing and a
// later one (the next redraw) has the answer. A replaced file is picked up
// within a minute or so.
type Reader struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	known   map[string]Info // found nodes
	missing map[string]bool // nodes the file does not have
	pending map[string]bool // nodes being looked for
	mod     time.Time       // modification time of the file the answers are from
	size    int64
	checked time.Time
}

// NewReader returns a Reader of the node list at path.
func NewReader(path string) *Reader {
	return &Reader{path: path, now: time.Now, known: map[string]Info{}, missing: map[string]bool{}, pending: map[string]bool{}}
}

// Lookup returns the node's entry. It never waits.
func (r *Reader) Lookup(node string) (Info, bool) {
	node = strings.TrimSpace(node)
	if !validNode(node) {
		return Info{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now().Sub(r.checked) >= readerRecheck {
		r.recheckLocked()
	}
	if in, ok := r.known[node]; ok {
		return in, true
	}
	if r.missing[node] || r.pending[node] || r.mod.IsZero() {
		return Info{}, false
	}
	r.pending[node] = true
	mod := r.mod
	go r.find(node, mod)
	return Info{}, false
}

// recheckLocked stats the file (one cheap system call a minute) and drops
// the answers when it was replaced.
func (r *Reader) recheckLocked() {
	r.checked = r.now()
	fi, err := os.Stat(r.path)
	if err != nil {
		r.forgetLocked(time.Time{}, 0) // no list: nothing is known
		return
	}
	if !fi.ModTime().Equal(r.mod) || fi.Size() != r.size {
		r.forgetLocked(fi.ModTime(), fi.Size())
	}
}

func (r *Reader) forgetLocked(mod time.Time, size int64) {
	r.known, r.missing = map[string]Info{}, map[string]bool{}
	r.mod, r.size = mod, size
}

// find looks for node in the file and keeps the answer, unless the file
// changed meanwhile (mod is the file it was asked for).
func (r *Reader) find(node string, mod time.Time) {
	in, ok, err := scanFor(r.path, node)
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pending, node)
	if err != nil || !r.mod.Equal(mod) {
		return // asked again on a later lookup
	}
	if len(r.known)+len(r.missing) >= readerMax {
		r.known, r.missing = map[string]Info{}, map[string]bool{}
	}
	if ok {
		r.known[node] = in
	} else {
		r.missing[node] = true
	}
}

// scanFor reads the list at path for node (a later line of the same node
// wins, as in Parse).
func scanFor(path, node string) (Info, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, false, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var found Info
	ok := false
	for sc.Scan() {
		line := strings.TrimPrefix(sc.Text(), "\ufeff")
		// Cheap test first: the line must start with the node and "|".
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, node) {
			continue
		}
		if l, err := Parse(strings.NewReader(t)); err == nil && len(l) == 1 && l[0].Node == node {
			found, ok = l[0], true
		}
	}
	return found, ok, sc.Err()
}
