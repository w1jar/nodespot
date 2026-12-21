package dv

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// IPSC3 masters (mode.IPSC3Server; the client side is in
// internal/dv/network/homebrew/ipsc3.go). A DMR+ connection whose master is
// an IPSC3 server, by its address or by the Server setting, logs in with the
// ipsc3 option. The mode then:
//
//   - tells the client the server's call channel as the only static, and
//     sends no TS1_n/TS2_n statics in the login (IPSC3 ignores them);
//   - never lets a dynamic tune lapse (the client links it again at the next
//     key-up); a note on the card says when its link has timed out;
//   - takes TG 400 from the radio as the unlink, like TG 4000 elsewhere;
//   - refuses a talkgroup the server's list does not have;
//   - on both slots of a duplex hat, tunes a talkgroup on its own slot.

// KeyServer is the DMR+ connection's Server setting: ServerAuto, ServerIPSC3
// or ServerIPSC2.
const KeyServer = "server"

// The choices of the Server setting.
const (
	ServerAuto  = ""      // IPSC3 when the address is a known IPSC3 server
	ServerIPSC3 = "ipsc3" // an IPSC3 server the node does not know
	ServerIPSC2 = "ipsc2" // DMR+ IPSC2 or another master, never IPSC3
)

var serverField = mode.Field{Key: KeyServer, Label: "Server software", Kind: mode.FieldSelect, Advanced: true,
	Options: []string{ServerAuto, ServerIPSC3, ServerIPSC2}, Default: ServerAuto,
	OptionLabels: map[string]string{ServerAuto: "Automatic", ServerIPSC3: "IPSC3", ServerIPSC2: "DMR+ IPSC2 or other"},
	Help: "IPSC3 servers (VKDMR, ZL, UK, US, FreeDMR-UK) link a talkgroup at your first key-up on it and drop it after a minute or two without voice; " +
		"nodespot then links it again before your next over. Automatic knows the IPSC3 servers by their address. Pick IPSC3 for one it does not know."}

// ipsc3Opts are the login OPTIONS an IPSC3 server reads. Typed in Extra
// network options without "options=", they still go to the master. The
// DashboardToken is a secret and has a field of its own (KeyDashboardToken).
var ipsc3Opts = map[string]bool{"forcedmo": true, "scaninclude": true, "scanexclude": true, "talkeralias": true}

// KeyDashboardToken is the IPSC3 dashboard token of a DMR+ connection: a
// write-only secret (never returned by the API, left out of a backup made
// without passwords, scrubbed from logs), sent as the login option
// DashboardToken=<token> when the connection logs in to IPSC3.
const KeyDashboardToken = "dashboard_token"

var dashboardTokenField = mode.Field{Key: KeyDashboardToken, Label: "IPSC3 dashboard token", Kind: mode.FieldPassword,
	Secret: true, WriteOnly: true, Advanced: true,
	Help: "Optional, IPSC3 servers only. The dashboard token of your hotspot, sent at login so the server's dashboard links it to your account."}

// ipsc3DashboardOpt is the DashboardToken login option of s ("" without a
// token). A token with ; or , in it would split the OPTIONS string, so it is
// refused when the settings are saved (checkDashboardToken).
func ipsc3DashboardOpt(s mode.Settings) string {
	if v := strings.TrimSpace(s.Get(KeyDashboardToken, "")); v != "" {
		return "DashboardToken=" + v
	}
	return ""
}

// checkDashboardToken refuses a token the OPTIONS string cannot carry. An
// '=' is let through, as Extra network options did before the token had its
// own setting: the master splits an option at its first '='.
func checkDashboardToken(s mode.Settings) error {
	if v := s.Get(KeyDashboardToken, ""); strings.ContainsAny(v, ";, \t") {
		return errors.New("the IPSC3 dashboard token cannot contain spaces, ';' or ','")
	}
	return nil
}

// ipsc3 is the IPSC3 server the settings s log in to, if any.
func (d def) ipsc3(env mode.Env, s mode.Settings) (mode.IPSC3Server, bool) {
	if d.ctlMode != ctl.ModeDMR || !mode.IsDMRPlus(d.name) {
		return mode.IPSC3Server{}, false
	}
	pick := strings.ToLower(strings.TrimSpace(s.Get(KeyServer, ServerAuto)))
	if pick == ServerIPSC2 {
		return mode.IPSC3Server{}, false
	}
	host, _, err := splitAddr(s.Get(KeyAddress, ""))
	if err == nil && host != "" {
		if srv, ok := env.IPSC3Server(host); ok {
			return srv, true
		}
	}
	if pick == ServerIPSC3 {
		return mode.IPSC3Server{Name: host, Hosts: []string{host}}, true
	}
	return mode.IPSC3Server{}, false
}

// IPSC3Of is the IPSC3 server the DMR+ connection name, with settings s,
// logs in to (false: none, or not a DMR+ connection), as a running mode
// decides it.
func IPSC3Of(name string, env mode.Env, s mode.Settings) (mode.IPSC3Server, bool) {
	d, ok := lookupDef(name)
	if !ok {
		return mode.IPSC3Server{}, false
	}
	return d.ipsc3(env, s)
}

// IPSC3Statics are the call channels of srv as statics: each on its own slot
// on a duplex hat (TS2 when the list gives none), else on TS2 (the server
// sends a simplex hotspot everything on TS2). The saved statics of the
// connection are not used: IPSC3 ignores them.
func IPSC3Statics(srv mode.IPSC3Server, duplex bool) []Static {
	var out []Static
	for _, t := range srv.Statics() {
		slot := 2
		if duplex && t.Slot == 1 {
			slot = 1
		}
		out = append(out, Static{Slot: slot, TG: int(t.TG)})
	}
	return SortStatics(out)
}

// IsIPSC3 reports whether the mode logs in to an IPSC3 server.
func (m *Mode) IsIPSC3() bool { return m.ipsc3 }

// IPSC3 is what the mode knows of the IPSC3 server it logs in to (false:
// none).
func (m *Mode) IPSC3() (mode.IPSC3Server, bool) {
	if !m.ipsc3 {
		return mode.IPSC3Server{}, false
	}
	return *m.server(), true
}

// server is what is known of the IPSC3 server; nil when the mode is not
// IPSC3.
func (m *Mode) server() *mode.IPSC3Server { return m.srv.Load() }

// srvRefresh is how often a running mode looks the server up again: the
// talkgroup lists are downloaded after the node starts and now and then.
const srvRefresh = time.Minute

// refreshServer looks the server up again, now and then (housekeeping's
// goroutine only: it owns srvAt), keeping the name
// and talkgroups the lookup knows (a server the node does not know keeps
// what it had).
func (m *Mode) refreshServer(now time.Time) {
	if !m.ipsc3 || now.Sub(m.srvAt) < srvRefresh {
		return
	}
	m.srvAt = now
	srv, ok := m.d.ipsc3(m.env, m.s)
	if !ok || len(srv.Talkgroups) == 0 {
		return
	}
	m.srv.Store(&srv)
	m.mu.Lock()
	n := m.n
	if ss, ok := n.(network.StaticsSetter); ok {
		ss.SetStatics(m.staticsLocked()) // the call channel may be known only now
	}
	m.mu.Unlock()
	if n != nil {
		m.campTimeouts(n)
	}
}

// ipsc3Statics are the server's call channels. With a tune per slot (a
// duplex hat) each is on its own slot (TS2 when the list gives none), so a
// key-up on the other slot does not pick it; else on either slot (the server
// sends a simplex hotspot everything on TS2). Not known when the server's
// list has not been downloaded.
func (m *Mode) ipsc3Statics() network.Statics {
	var st network.Statics
	for _, t := range m.server().Statics() {
		st.Known = true
		slot := 0
		if m.perSlot {
			slot = 2
			if t.Slot == 1 {
				slot = 1
			}
		}
		st.Slot[slot] = append(st.Slot[slot], t.TG)
	}
	return st
}

// ipsc3Refuse is the reason a tune to the group talkgroup tg is refused:
// the server's list does not have it. "" when it may be tuned (the list is
// not known, a private call, one of the server's own talkgroups).
func (m *Mode) ipsc3Refuse(tg uint32, private bool) string {
	if !m.ipsc3 || private || mode.IPSC3Special(tg) {
		return ""
	}
	srv := m.server()
	if len(srv.Talkgroups) == 0 {
		return ""
	}
	if _, ok := srv.Talkgroup(tg); ok {
		return ""
	}
	name := srv.Name
	if name == "" {
		name = "this IPSC3 server"
	}
	return fmt.Sprintf("TG %d is not a talkgroup on %s", tg, name)
}

// TargetSlot is the slot target id belongs on when it names none: on IPSC3
// the slot the server's list gives the talkgroup (1 or 2), else 0 (the
// engine's default applies). A group talkgroup only: a private call has
// no slot of its own.
func (m *Mode) TargetSlot(id string) int {
	if !m.ipsc3 {
		return 0
	}
	tg, err := strconv.ParseUint(strings.TrimSpace(id), 10, 32)
	if err != nil {
		return 0 // a private call ("p123") or not a talkgroup
	}
	return m.ipsc3Slot(uint32(tg))
}

// ipsc3Slot is the slot of tg on the server (1 or 2; 0 unknown).
func (m *Mode) ipsc3Slot(tg uint32) int {
	if !m.ipsc3 {
		return 0
	}
	t, _ := m.server().Talkgroup(tg)
	return t.Slot
}

// ipsc3TGName is the server's name of tg ("" unknown).
func (m *Mode) ipsc3TGName(tg uint32) string {
	if !m.ipsc3 {
		return ""
	}
	t, _ := m.server().Talkgroup(tg)
	return t.Name
}

// isUnlinkTG reports whether a call from the radio to tg unlinks: TG 4000,
// and TG 400 on IPSC3.
func (m *Mode) isUnlinkTG(tg uint32) bool {
	return tg == unlinkTG || (m.ipsc3 && tg == mode.IPSC3UnlinkTG)
}

// LinkLapsedNote is the card's note while the tuned talkgroup's link on an
// IPSC3 server has timed out.
func LinkLapsedNote(tg uint32) string {
	return fmt.Sprintf("Link to TG %d timed out: the server plays its call channel until your next key-up links it again", tg)
}

// campCheck is housekeeping's look at the links of an IPSC3 mode, once a
// second: the status lists the tunes whose link is down (LinkDown) and the
// note says when the tuned talkgroup's link has lapsed; both go when it is
// up again.
func (m *Mode) campCheck(now time.Time) {
	if !m.ipsc3 {
		return
	}
	m.mu.Lock()
	if now.Sub(m.campAt) < time.Second {
		m.mu.Unlock()
		return
	}
	m.campAt = now
	c, ok := m.n.(network.Camper)
	var keys []int
	if m.perSlot {
		for k := range m.tunes {
			keys = append(keys, k)
		}
	} else if m.target != nil {
		keys = append(keys, 0)
	}
	sort.Ints(keys)
	var downs []mode.LinkDown
	var ups []mode.LinkUp
	if ok && m.loggedIn && !m.pending {
		for _, k := range keys {
			if m.tx == 0 {
				if tg, slot, down := m.linkDownLocked(c, k); down {
					downs = append(downs, mode.LinkDown{Slot: slot, TG: tg})
					continue
				}
			}
			if u, up := m.linkUpLocked(c, k, now); up {
				ups = append(ups, u)
			}
		}
	}
	changed := !slices.Equal(downs, m.linkDown) || !slices.EqualFunc(ups, m.linkUp, sameLinkUp)
	m.linkDown, m.linkUp = downs, ups
	prev := m.campNote
	note := ""
	if len(downs) > 0 {
		note = LinkLapsedNote(downs[0].TG)
	}
	m.campNote = note
	m.mu.Unlock()
	if note == prev {
		if changed {
			st := m.Status()
			m.Emit(mode.Event{Kind: mode.EventState, State: st.State, Text: st.Detail})
		}
		return
	}
	if note != "" {
		m.SetNote(note)
	} else if m.Base.Status().Note == prev {
		m.SetNote("") // only the note this check set
	}
}

// ipsc3NetConfig marks the network config of an IPSC3 login.
func ipsc3NetConfig(cfg *ctl.NetConfig) {
	cfg.Options["ipsc3"] = "true"
}

// campTimeouts gives the client the server's link timeouts.
func (m *Mode) campTimeouts(n network.Network) {
	if !m.ipsc3 {
		return
	}
	if c, ok := n.(network.Camper); ok {
		c.SetCampTimeouts(m.server().CampTimeout)
	}
}

// linkDownLocked reports whether the tune on rx index k (0: the mode's one
// tune) is a dynamic talkgroup the server has no link to now, as far as the
// client c knows: the link lapsed, or another talkgroup took it. slot is
// the tune's timeslot.
func (m *Mode) linkDownLocked(c network.Camper, k int) (tg uint32, slot int, down bool) {
	nt, ok := m.tuneKeyLocked(k)
	if !ok || nt.Private || mode.IPSC3Special(nt.TG) || m.staticsLocked().Has(nt.Slot, nt.TG) {
		return 0, 0, false
	}
	slot = nt.Slot
	if k != 0 {
		slot = k
	}
	if ctg, live := c.Camp(slot); ctg != nt.TG || !live {
		return nt.TG, slot, true
	}
	return 0, 0, false
}

// linkHold is how recent the last voice on a link must be for a call to
// hold it: voice frames come every 60 ms, so a link refreshed this lately
// is in a call. Its drop time is then not sent: it moves with each frame.
const linkHold = 1500 * time.Millisecond

// linkUpLocked is the link of the tune on rx index k (as linkDownLocked)
// while it is up: when it drops with no more voice, or held by a call.
func (m *Mode) linkUpLocked(c network.Camper, k int, now time.Time) (mode.LinkUp, bool) {
	cc, ok := c.(network.CampClock)
	if !ok {
		return mode.LinkUp{}, false
	}
	nt, ok := m.tuneKeyLocked(k)
	if !ok || nt.Private || mode.IPSC3Special(nt.TG) || m.staticsLocked().Has(nt.Slot, nt.TG) {
		return mode.LinkUp{}, false
	}
	slot := nt.Slot
	if k != 0 {
		slot = k
	}
	tg, until, window := cc.CampUntil(slot)
	if tg != nt.TG || !until.After(now) {
		return mode.LinkUp{}, false
	}
	u := mode.LinkUp{Slot: slot, TG: tg, Seconds: int(window.Round(time.Second) / time.Second)}
	if m.tx == 0 && until.Sub(now) <= window-linkHold {
		u.Until = until.UTC().Truncate(time.Second)
	}
	return u, true
}

func sameLinkUp(a, b mode.LinkUp) bool {
	return a.Slot == b.Slot && a.TG == b.TG && a.Seconds == b.Seconds && a.Until.Equal(b.Until)
}

// LinkDown reports whether target t is the mode's tune and an IPSC3
// talkgroup whose link is down (see linkDownLocked). The engine then
// dials it again when the operator picks it, so the tune links it,
// instead of leaving a target it takes as linked already.
func (m *Mode) LinkDown(t mode.Target) bool {
	if !m.ipsc3 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.n.(network.Camper)
	if !ok || !m.loggedIn || m.pending {
		return false
	}
	k := 0
	if m.perSlot {
		k = t.Slot
	}
	tg, _, down := m.linkDownLocked(c, k)
	return down && strconv.FormatUint(uint64(tg), 10) == strings.TrimSpace(t.ID)
}
