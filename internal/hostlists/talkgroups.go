package hostlists

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxTGNumber is the largest DMR talkgroup (24 bits).
const maxTGNumber = 16777215

// TGNetwork maps a mode name (bm, tgif, beacon) to its talkgroup list mode; "" for a
// mode with no list.
func TGNetwork(network string) string {
	switch strings.ToLower(network) {
	case "bm", "brandmeister":
		return ModeBMTG
	case "tgif":
		return ModeTGIFTG
	case "beacon":
		return ModeBeaconTG
	}
	return ""
}

// ParseTalkgroups reads a talkgroup list as the networks serve it, in any of
// the shapes below (the parser is tolerant on purpose):
//
//	BrandMeister  {"91":"World-wide","93":"North America"}
//	TGIF          [{"id":"101","name":"Tac-101","description":"..."}]
//
// An array of objects (id or talkgroup; name or title, any case, numbers or
// strings) and an object whose keys are the numbers (the values being the
// name, or an object with a name) both work, also wrapped in an object under
// talkgroups, data, items or result. Entries without a number from 1 to
// 16777215 or without a name are skipped, the first of a repeated number
// wins, names are cleaned and cut to 64 characters. The result is ordered by
// number; Value is the number, Name the name.
func ParseTalkgroups(data []byte) []Item {
	var v any
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil
	}
	seen := map[int]string{}
	collectTG(v, seen, 0)
	nums := make([]int, 0, len(seen))
	for n := range seen {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	out := make([]Item, 0, len(nums))
	for _, n := range nums {
		out = append(out, Item{Value: strconv.Itoa(n), Name: seen[n]})
	}
	return out
}

func collectTG(v any, seen map[int]string, depth int) {
	if depth > 3 {
		return
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if o, ok := e.(map[string]any); ok {
				addTG(seen, pick(o, "id", "talkgroup", "tg", "number"), pick(o, "name", "title", "label"))
			}
		}
	case map[string]any:
		for _, k := range []string{"talkgroups", "talkgroup", "data", "items", "result"} {
			for key, val := range x {
				if strings.EqualFold(key, k) {
					switch val.(type) {
					case []any, map[string]any:
						collectTG(val, seen, depth+1)
						return
					}
				}
			}
		}
		for k, val := range x {
			switch y := val.(type) {
			case string:
				addTG(seen, k, y)
			case map[string]any:
				addTG(seen, k, pick(y, "name", "title", "label"))
			}
		}
	}
}

// pick returns the first present key (case-insensitive) as text.
func pick(o map[string]any, keys ...string) string {
	for _, k := range keys {
		for key, v := range o {
			if !strings.EqualFold(key, k) {
				continue
			}
			switch y := v.(type) {
			case string:
				return y
			case json.Number:
				return y.String()
			}
		}
	}
	return ""
}

func addTG(seen map[int]string, id, name string) {
	id = strings.TrimSpace(id)
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 || n > maxTGNumber || (len(id) > 1 && id[0] == '0') {
		return
	}
	name = cleanText(name, 64)
	if name == "" {
		return
	}
	if _, dup := seen[n]; !dup {
		seen[n] = name
	}
}

// TGName is the name of talkgroup tg on network (bm, tgif or beacon), "" when the list
// is not downloaded or does not know it.
func (m *Manager) TGName(network, tg string) string {
	mode := TGNetwork(network)
	if mode == "" {
		return ""
	}
	m.mu.Lock()
	l := m.lists[mode]
	m.mu.Unlock()
	if l == nil {
		return ""
	}
	return l.name(tg)
}

func (l *loaded) name(tg string) string {
	l.once.Do(func() { l.byNum = tgMap(l.items) })
	return l.byNum[normTG(tg)]
}

func tgMap(items []Item) map[string]string {
	m := make(map[string]string, len(items))
	for _, it := range items {
		m[normTG(it.Value)] = it.Name
	}
	return m
}

// normTG is a talkgroup number without spaces or leading zeros.
func normTG(s string) string { return strings.TrimLeft(strings.TrimSpace(s), "0") }

// TGFiles reads the talkgroup lists the web app keeps in a directory, for the
// node daemon (a separate process). It re-reads a file when it changed, looking
// at most every minute, so a lookup is cheap enough for every status update.
type TGFiles struct {
	dir string
	now func() time.Time

	mu    sync.Mutex
	lists map[string]*tgFile
}

type tgFile struct {
	checked time.Time
	size    int64
	mod     time.Time
	names   map[string]string
}

// NewTGFiles returns a reader of the files in dir.
func NewTGFiles(dir string) *TGFiles {
	return &TGFiles{dir: dir, now: time.Now, lists: map[string]*tgFile{}}
}

// Name is the name of talkgroup tg on network (bm, tgif or beacon); "" when the file
// is missing or unusable or has no such talkgroup.
func (f *TGFiles) Name(network, tg string) string {
	mode := TGNetwork(network)
	if f == nil || mode == "" {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	c := f.lists[mode]
	if c != nil && now.Sub(c.checked) < time.Minute {
		return c.names[normTG(tg)]
	}
	p := filepath.Join(f.dir, files[mode])
	fi, err := statRegular(p)
	if err != nil {
		delete(f.lists, mode)
		return ""
	}
	if c != nil && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
		c.checked = now
		return c.names[normTG(tg)]
	}
	data, err := readFile(p)
	if err != nil {
		return ""
	}
	nc := &tgFile{checked: now, size: fi.Size(), mod: fi.ModTime(), names: tgMap(ParseTalkgroups(data))}
	f.lists[mode] = nc
	return nc.names[normTG(tg)]
}

// TGLabel is "TG 91 World-wide": the number with its name when known.
func TGLabel(tg uint32, name string) string {
	if name == "" {
		return fmt.Sprintf("TG %d", tg)
	}
	return fmt.Sprintf("TG %d %s", tg, name)
}
