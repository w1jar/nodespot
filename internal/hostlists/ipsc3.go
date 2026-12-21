package hostlists

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/useragent"
)

// IPSC3 servers: the directory at api.ipsc3.net lists every IPSC3 master with
// its host names and talkgroups, and each server's own API (/api/ipsc3view)
// adds the idle timeout of a linked talkgroup. The result is one compact JSON
// file, IPSC3_Servers.json, holding []mode.IPSC3Server. Like the talkgroup
// lists it is optional (a failure never fails a refresh), and the per-server
// view is optional too: without it the timeouts stay 0 (unknown).
const (
	// ModeIPSC3 is the IPSC3 server list.
	ModeIPSC3 = "ipsc3"
	// IPSC3DirectoryURL is the directory of IPSC3 servers.
	IPSC3DirectoryURL = "https://api.ipsc3.net/"
	// MaxIPSC3View caps one server's view download.
	MaxIPSC3View = 2 << 20
	// IPSC3ViewTimeout bounds one server's view download.
	IPSC3ViewTimeout = 15 * time.Second

	ipsc3Parallel   = 4
	maxIPSC3Servers = 100
	maxIPSC3TGs     = 5000
)

// ipsc3ViewURL is where a server's own API is, given its host name.
func (m *Manager) ipsc3ViewURL(host string) string {
	if m.o.IPSC3ViewURL != nil {
		return m.o.IPSC3ViewURL(host)
	}
	return "https://" + host + "/api/ipsc3view"
}

type ipsc3DirFile struct {
	Servers []struct {
		ID       string `json:"id"`
		Hostname string `json:"hostname"`
		MMDVM    []struct {
			Address string `json:"address"`
		} `json:"mmdvm"`
		Talkgroups []struct {
			TG           int64    `json:"tg"`
			Name         string   `json:"name"`
			Slot         int      `json:"slot"`
			Static       bool     `json:"static"`
			Restrictions []string `json:"restrictions"`
		} `json:"talkgroups"`
	} `json:"servers"`
}

// ParseIPSC3Directory reads the api.ipsc3.net directory into servers: the
// ID, a short name (the built-in one for a known ID, else the ID without
// "ipsc3-" in capitals), the hosts (the host name, every MMDVM address and
// the built-in addresses of a known ID, lower case, no repeats) and the
// talkgroups ordered by number (a number outside 1 to 16777215 and a repeated
// one are dropped). CampTimeout is left 0; see ParseIPSC3View. The result is
// ordered as the directory is. Passwords in the directory are not kept.
func ParseIPSC3Directory(data []byte) []mode.IPSC3Server {
	var d ipsc3DirFile
	if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &d) != nil {
		return nil
	}
	var out []mode.IPSC3Server
	seen := map[string]bool{}
	for _, s := range d.Servers {
		id := strings.ToLower(strings.TrimSpace(s.ID))
		if id == "" || seen[id] || len(out) >= maxIPSC3Servers {
			continue
		}
		seen[id] = true
		srv := mode.IPSC3Server{ID: id, Name: ipsc3Name(id)}
		hosts := []string{s.Hostname}
		for _, a := range s.MMDVM {
			hosts = append(hosts, a.Address)
		}
		for _, k := range mode.KnownIPSC3 {
			if k.ID == id {
				hosts = append(hosts, k.Hosts...)
			}
		}
		srv.Hosts = cleanHosts(hosts)
		if len(srv.Hosts) == 0 {
			continue
		}
		tgs := map[uint32]bool{}
		for _, t := range s.Talkgroups {
			name := cleanText(t.Name, 64)
			if t.TG < 1 || t.TG > maxTGNumber || tgs[uint32(t.TG)] || len(srv.Talkgroups) >= maxIPSC3TGs {
				continue
			}
			tgs[uint32(t.TG)] = true
			slot := t.Slot
			if slot != 1 && slot != 2 {
				slot = 0
			}
			listenOnly := false
			for _, r := range t.Restrictions {
				if strings.EqualFold(strings.TrimSpace(r), "listen_only") {
					listenOnly = true
				}
			}
			srv.Talkgroups = append(srv.Talkgroups, mode.IPSC3Talkgroup{TG: uint32(t.TG), Name: name, Slot: slot, Static: t.Static, ListenOnly: listenOnly})
		}
		sort.Slice(srv.Talkgroups, func(i, j int) bool { return srv.Talkgroups[i].TG < srv.Talkgroups[j].TG })
		out = append(out, srv)
	}
	return out
}

// ipsc3Name is the short name of a server ID.
func ipsc3Name(id string) string {
	for _, k := range mode.KnownIPSC3 {
		if k.ID == id {
			return k.Name
		}
	}
	return strings.ToUpper(strings.TrimPrefix(id, "ipsc3-"))
}

func cleanHosts(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range in {
		h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
		if h == "" || seen[h] || len(h) > 255 || strings.ContainsAny(h, " /\\?#@") {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

// viewHost reports whether a server's view may be fetched from host: a DNS
// name with a dot, not an IP address or a local name (the host name comes
// from the downloaded directory).
func viewHost(host string) bool {
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.ContainsAny(host, ":[]") {
		return false
	}
	return true
}

// IPSC3View is what is used from a server's /api/ipsc3view: per talkgroup
// the idle timeout and the listen-only flag.
type IPSC3View struct {
	CampTimeout map[uint32]int
	ListenOnly  map[uint32]bool
}

// ParseIPSC3View reads the talkgroups of a server's ipsc3view document.
func ParseIPSC3View(data []byte) (IPSC3View, error) {
	var v struct {
		Talkgroups []struct {
			TG          int64 `json:"talkgroup"`
			CampTimeout int   `json:"camp_timeout_seconds"`
			ListenOnly  bool  `json:"listen_only"`
		} `json:"talkgroups"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &v); err != nil {
		return IPSC3View{}, err
	}
	out := IPSC3View{CampTimeout: map[uint32]int{}, ListenOnly: map[uint32]bool{}}
	for _, t := range v.Talkgroups {
		if t.TG < 1 || t.TG > maxTGNumber {
			continue
		}
		if t.CampTimeout > 0 && t.CampTimeout <= 86400*7 {
			out.CampTimeout[uint32(t.TG)] = t.CampTimeout
		}
		if t.ListenOnly {
			out.ListenOnly[uint32(t.TG)] = true
		}
	}
	return out, nil
}

// Apply adds the view's timeouts and listen-only flags to the server's talkgroups.
func (v IPSC3View) Apply(s *mode.IPSC3Server) {
	for i := range s.Talkgroups {
		t := &s.Talkgroups[i]
		if c := v.CampTimeout[t.TG]; c > 0 {
			t.CampTimeout = c
		}
		if v.ListenOnly[t.TG] {
			t.ListenOnly = true
		}
	}
}

// ParseIPSC3Servers reads the saved file (a JSON array of servers), dropping
// servers without ID or host.
func ParseIPSC3Servers(data []byte) []mode.IPSC3Server {
	var in []mode.IPSC3Server
	if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &in) != nil {
		return nil
	}
	out := in[:0]
	for _, s := range in {
		if s.ID != "" && len(s.Hosts) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func ipsc3Items(servers []mode.IPSC3Server) []Item {
	items := make([]Item, 0, len(servers))
	for _, s := range servers {
		items = append(items, Item{Value: s.ID, Name: s.Name, Detail: fmt.Sprintf("%d talkgroups", len(s.Talkgroups)), Address: s.Hosts[0]})
	}
	return items
}

// fetchIPSC3 downloads the directory, then every server's view (a few at a
// time; a failed view leaves that server's timeouts as they were in the last
// good list, else 0), and saves the compact result.
func (m *Manager) fetchIPSC3(ctx context.Context) error {
	m.mu.Lock()
	old := m.lists[ModeIPSC3]
	m.mu.Unlock()

	dctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	data, err := m.getLimited(dctx, m.tgURL(ModeIPSC3), MaxFile)
	if err != nil {
		return err
	}
	servers := ParseIPSC3Directory(data)
	if len(servers) == 0 {
		return errors.New("the downloaded list was rejected: the list has no usable entries")
	}
	if old != nil { // timeouts of the last good copy, for servers whose view fails below
		prev := map[string]mode.IPSC3Server{}
		for _, s := range old.ipsc3 {
			prev[s.ID] = s
		}
		for i := range servers {
			if p, ok := prev[servers[i].ID]; ok {
				for j := range servers[i].Talkgroups {
					t := &servers[i].Talkgroups[j]
					if pt, ok := p.Talkgroup(t.TG); ok {
						t.CampTimeout = pt.CampTimeout
					}
				}
			}
		}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, ipsc3Parallel)
	for i := range servers {
		s := &servers[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if !viewHost(s.Hosts[0]) && m.o.IPSC3ViewURL == nil {
				return // the directory named no public host for it
			}
			vctx, cancel := context.WithTimeout(ctx, IPSC3ViewTimeout)
			defer cancel()
			b, err := m.getLimited(vctx, m.ipsc3ViewURL(s.Hosts[0]), MaxIPSC3View)
			if err != nil {
				m.o.Logger.Printf("hostlists: ipsc3 %s: %v", s.ID, err)
				return
			}
			v, err := ParseIPSC3View(b)
			if err != nil {
				m.o.Logger.Printf("hostlists: ipsc3 %s: %v", s.ID, err)
				return
			}
			v.Apply(s)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}

	out, err := json.Marshal(servers)
	if err != nil {
		return err
	}
	l, err := load(ModeIPSC3, out)
	if err != nil {
		return fmt.Errorf("the downloaded list was rejected: %w", err)
	}
	p := m.path(ModeIPSC3)
	tmp, err := os.CreateTemp(m.o.Dir, ".dl-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()
	if _, err := tmp.Write(out); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, p); err != nil {
		return err
	}
	now := m.o.Now()
	m.mu.Lock()
	m.lists[ModeIPSC3] = l
	m.meta[ModeIPSC3] = fileMeta{Updated: now, Checked: now}
	m.mu.Unlock()
	return nil
}

// getLimited GETs u and returns the body, at most limit bytes.
func (m *Manager) getLimited(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", useragent.For(m.o.Version))
	resp, err := m.o.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("the download is larger than %d MiB", limit>>20)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("the download is larger than %d MiB", limit>>20)
	}
	return b, nil
}

// IPSC3Servers are the downloaded IPSC3 servers (nil: no list yet).
func (m *Manager) IPSC3Servers() []mode.IPSC3Server {
	m.mu.Lock()
	l := m.lists[ModeIPSC3]
	m.mu.Unlock()
	if l == nil {
		return nil
	}
	return append([]mode.IPSC3Server(nil), l.ipsc3...)
}

// IPSC3Server finds the downloaded server at host (any case).
func (m *Manager) IPSC3Server(host string) (mode.IPSC3Server, bool) {
	for _, s := range m.IPSC3Servers() {
		if s.HasHost(host) {
			return s, true
		}
	}
	return mode.IPSC3Server{}, false
}

// ipsc3Cache keeps the parsed file of each directory until it changes.
var ipsc3Cache = struct {
	sync.Mutex
	m map[string]*ipsc3Cached
}{m: map[string]*ipsc3Cached{}}

type ipsc3Cached struct {
	size    int64
	mod     time.Time
	servers []mode.IPSC3Server
}

// IPSC3ServersFile reads the IPSC3 server file in dir for the node daemon (a
// separate process). The parsed file is kept until its size or time changes,
// so a lookup costs one stat. Nil when the file is missing or unusable. The
// result is shared: do not change it.
func IPSC3ServersFile(dir string) []mode.IPSC3Server {
	p := filepath.Join(dir, files[ModeIPSC3])
	fi, err := statRegular(p)
	ipsc3Cache.Lock()
	defer ipsc3Cache.Unlock()
	if err != nil {
		delete(ipsc3Cache.m, dir)
		return nil
	}
	if c := ipsc3Cache.m[dir]; c != nil && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
		return c.servers
	}
	data, err := readFile(p)
	if err != nil {
		delete(ipsc3Cache.m, dir)
		return nil
	}
	c := &ipsc3Cached{size: fi.Size(), mod: fi.ModTime(), servers: ParseIPSC3Servers(data)}
	ipsc3Cache.m[dir] = c
	return c.servers
}

// IPSC3ServerFile is the IPSC3 server of the file in dir that has host (a
// name or address, any case, such as the master address typed in the
// settings); false when the file is missing or has no such host.
func IPSC3ServerFile(dir, host string) (mode.IPSC3Server, bool) {
	for _, s := range IPSC3ServersFile(dir) {
		if s.HasHost(host) {
			return s, true
		}
	}
	return mode.IPSC3Server{}, false
}
