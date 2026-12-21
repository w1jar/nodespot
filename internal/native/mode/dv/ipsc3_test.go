package dv

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// testIPSC3 is a downloaded IPSC3 server: 505 is the call channel on TS2,
// 3120 a dynamic talkgroup on TS1 with a 90 s link timeout.
var testIPSC3 = mode.IPSC3Server{ID: "ipsc3-vkdmr", Name: "VKDMR", Hosts: []string{"ipsc3.vkdmr.com", "44.136.160.146"},
	Talkgroups: []mode.IPSC3Talkgroup{
		{TG: 505, Name: "VK call", Slot: 2, Static: true},
		{TG: 3120, Name: "Wide", Slot: 1, CampTimeout: 90},
		{TG: 3121, Name: "Listen", Slot: 1, ListenOnly: true},
	}}

func ipsc3Env(srv mode.IPSC3Server) mode.Env {
	return mode.Env{Callsign: "N0CALL", IPSC3: func(host string) (mode.IPSC3Server, bool) {
		if srv.HasHost(host) {
			return srv, true
		}
		return mode.IPSC3Server{}, false
	}}
}

func ipsc3Vals(extra map[string]string) map[string]string {
	v := map[string]string{KeyDMRID: "1234567", KeyAddress: "ipsc3.vkdmr.com:55555"}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

// The IPSC3 dashboard token is a write-only secret of its own: never in the
// API's settings nor in a backup made without passwords (both use Redact),
// scrubbed from logs (Secrets), refused in Extra network options, and
// refused when the OPTIONS string could not carry it.
func TestIPSC3DashboardToken(t *testing.T) {
	d, _ := lookupDef(mode.DMR)
	sp := d.spec()
	f, ok := sp.Field(KeyDashboardToken)
	if !ok || !f.Secret || !f.WriteOnly {
		t.Fatalf("dashboard token field %+v, want a write-only secret", f)
	}
	s := mode.Settings{Values: ipsc3Vals(map[string]string{KeyDashboardToken: "example-token", KeyOptions: "ForceDMO=1"})}
	red, set := sp.Redact(s)
	if strings.Contains(fmt.Sprint(red.Values), "example-token") || !set[KeyDashboardToken] {
		t.Errorf("redacted %v set %v", red.Values, set)
	}
	if got := sp.Secrets(s); !slices.Contains(got, "example-token") {
		t.Errorf("secrets %v", got)
	}
	in := mode.Settings{Values: ipsc3Vals(map[string]string{KeyOptions: "ForceDMO=1,DashboardToken=example-token"})}
	if err := sp.CheckEnv(ipsc3Env(testIPSC3), in); err == nil || strings.Contains(err.Error(), "example-token") {
		t.Errorf("token in options: %v", err)
	}
	bad := mode.Settings{Values: ipsc3Vals(map[string]string{KeyDashboardToken: "a;b"})}
	if err := sp.CheckEnv(ipsc3Env(testIPSC3), bad); err == nil {
		t.Error("a token with ; was accepted")
	}
}

// The login of a DMR+ connection to an IPSC3 server carries the ipsc3
// option and no TS1_n/TS2_n statics (IPSC3 ignores them); the options IPSC3
// reads go to the master also when typed without "options=". The Server
// setting decides for an address: DMR+ IPSC2 never is one, IPSC3 always is,
// and Automatic knows the built-in servers without a downloaded list.
func TestIPSC3NetConfig(t *testing.T) {
	d, _ := lookupDef(mode.DMR)
	opts := "options=TS1_1=91;ForceDMO=1,TalkerAlias=1"
	for _, c := range []struct {
		name   string
		env    mode.Env
		vals   map[string]string
		ipsc3  bool
		master string
	}{
		{"downloaded", ipsc3Env(testIPSC3), ipsc3Vals(map[string]string{KeyOptions: opts, KeyDashboardToken: "tok"}), true, "ForceDMO=1;TalkerAlias=1;DashboardToken=tok"},
		{"built in", mode.Env{Callsign: "N0CALL"}, ipsc3Vals(map[string]string{KeyOptions: opts, KeyStatics: "2:505", KeyDashboardToken: "tok"}), true, "ForceDMO=1;TalkerAlias=1;DashboardToken=tok"},
		{"HAMNET address", mode.Env{Callsign: "N0CALL"}, ipsc3Vals(map[string]string{KeyAddress: "44.136.160.151"}), true, ""},
		{"IPSC2 picked", ipsc3Env(testIPSC3), ipsc3Vals(map[string]string{KeyOptions: opts, KeyServer: ServerIPSC2, KeyDashboardToken: "tok"}), false, "TS2_1=91;ForceDMO=1;TalkerAlias=1"},
		{"IPSC3 picked", mode.Env{Callsign: "N0CALL"}, ipsc3Vals(map[string]string{KeyAddress: "new.example:55555", KeyServer: ServerIPSC3}), true, ""},
		{"another master", mode.Env{Callsign: "N0CALL"}, ipsc3Vals(map[string]string{KeyAddress: "192.0.2.4"}), false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, _, err := d.netConfig(c.env, mode.Settings{Values: c.vals})
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Options["ipsc3"] == "true"; got != c.ipsc3 {
				t.Errorf("ipsc3 option %t, want %t (%v)", got, c.ipsc3, cfg.Options)
			}
			if c.ipsc3 && strings.Contains(cfg.Options["options"], "TS") {
				t.Errorf("statics in an IPSC3 login: %q", cfg.Options["options"])
			}
			if c.master != "" && !strings.Contains(cfg.Options["options"], c.master) {
				t.Errorf("master options %q, want %q", cfg.Options["options"], c.master)
			}
			if _, ok := cfg.Options[KeyServer]; ok {
				t.Error("the Server setting went to the network")
			}
			if _, ok := cfg.Options[KeyDashboardToken]; ok {
				t.Error("the dashboard token went to the network as a client option")
			}
			if !c.ipsc3 && strings.Contains(cfg.Options["options"], "DashboardToken") {
				t.Errorf("dashboard token sent to a master that is not IPSC3: %q", cfg.Options["options"])
			}
		})
	}
}

// campNet is a network with IPSC3 links (network.Camper) and statics.
type campNet struct {
	*chanNet
	mu      sync.Mutex
	camp    map[int]uint32
	live    bool
	statics network.Statics
	to      func(uint32) time.Duration
	until   time.Time // CampUntil's drop time; zero: CampUntil reports no link
}

func (n *campNet) SetCampTimeouts(f func(uint32) time.Duration) { n.mu.Lock(); n.to = f; n.mu.Unlock() }
func (n *campNet) Camp(slot int) (uint32, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.camp[slot], n.live
}
func (n *campNet) CampUntil(slot int) (uint32, time.Time, time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.until.IsZero() {
		return 0, time.Time{}, 0
	}
	return n.camp[slot], n.until, 88 * time.Second
}
func (n *campNet) setUntil(u time.Time)          { n.mu.Lock(); n.until = u; n.mu.Unlock() }
func (n *campNet) setLive(v bool)                { n.mu.Lock(); n.live = v; n.mu.Unlock() }
func (n *campNet) SetStatics(st network.Statics) { n.mu.Lock(); n.statics = st; n.mu.Unlock() }
func (n *campNet) OnUnwanted(func(int, uint32))  {}

// Retune does what the Homebrew client does: a talkgroup whose link has
// lapsed is remembered, not linked (no Tune on the channel).
func (n *campNet) Retune(ctx context.Context, t ctl.Target) error {
	n.mu.Lock()
	lapsed := !t.Private && n.camp[t.Slot] == t.TG && !n.live
	n.mu.Unlock()
	if lapsed {
		return nil
	}
	return n.Tune(ctx, t)
}

var _ network.Camper = (*campNet)(nil)

func (n *campNet) Tune(ctx context.Context, t ctl.Target) error {
	n.mu.Lock()
	if !t.Private {
		n.camp[t.Slot] = t.TG
		n.camp[0] = t.TG
	}
	n.mu.Unlock()
	return n.chanNet.Tune(ctx, t)
}

func startIPSC3Mode(t *testing.T, env mode.Env, vals map[string]string) (*Mode, *campNet, network.Sink) {
	t.Helper()
	n := &campNet{chanNet: newChanNet(network.CodecAMBE), camp: map[int]uint32{}, live: true}
	m, err := New(mode.DMR, env, mode.Settings{Values: vals}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour, Tick: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsIPSC3() {
		t.Fatal("not IPSC3")
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	sink.Login(ctl.LoginOK, "")
	return m, n, sink
}

// The client is told the server's call channel as the static and its link
// timeouts; a talkgroup the server does not have is refused, from the
// tuner and from the radio (the call is not passed on); TG 400 from the
// radio unlinks; the server's own talkgroups pass; a tune never lapses.
func TestIPSC3Mode(t *testing.T) {
	m, n, _ := startIPSC3Mode(t, ipsc3Env(testIPSC3), ipsc3Vals(nil))
	n.mu.Lock()
	st, to := n.statics, n.to
	n.mu.Unlock()
	if !st.Known || !st.Has(2, 505) || st.Has(1, 3120) {
		t.Errorf("statics %+v", st)
	}
	if to == nil || to(3120) != 90*time.Second || to(505) != 0 {
		t.Error("link timeouts not told")
	}
	if m.dynamicTunes() {
		t.Error("an IPSC3 tune lapses")
	}

	err := m.Connect(context.Background(), mode.Target{ID: "9999"})
	if err == nil || !strings.Contains(err.Error(), "TG 9999 is not a talkgroup on VKDMR") {
		t.Fatalf("Connect to an unknown TG: %v", err)
	}
	quiet(t, n.tunes, "tune")

	if err := m.Connect(context.Background(), mode.Target{ID: "3120"}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.TG != 3120 {
		t.Errorf("tune %+v", tu)
	}
	if got := m.tgName("3120"); got != "Wide" {
		t.Errorf("name %q", got)
	}

	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 9999}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("radio call to an unknown TG: %v", err)
	}
	if note := m.Status().Note; !strings.Contains(note, "TG 9999 is not a talkgroup on VKDMR") {
		t.Errorf("note %q", note)
	}
	quiet(t, n.starts, "StartTX")

	// The parrot and the scan talkgroup are the server's own: not refused.
	if msg := m.ipsc3Refuse(9990, false); msg != "" {
		t.Error(msg)
	}
	if msg := m.ipsc3Refuse(777, false); msg != "" {
		t.Error(msg)
	}

	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 400}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("TG 400: %v", err)
	}
	recvT(t, n.unl, "unlink")
	if got := targetID(m); got != "" {
		t.Errorf("target %q after TG 400", got)
	}
}

// Without the server's list nothing is refused: the node cannot tell.
func TestIPSC3UnknownListRefusesNothing(t *testing.T) {
	m, n, _ := startIPSC3Mode(t, mode.Env{Callsign: "N0CALL"}, ipsc3Vals(nil))
	if err := m.Connect(context.Background(), mode.Target{ID: "9999"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	n.mu.Lock()
	known := n.statics.Known
	n.mu.Unlock()
	if known {
		t.Error("statics known without the list")
	}
}

// The note says when the tuned talkgroup's link has timed out, and goes
// when it is up again.
func TestIPSC3LinkLapsedNote(t *testing.T) {
	m, n, _ := startIPSC3Mode(t, ipsc3Env(testIPSC3), ipsc3Vals(nil))
	if err := m.Connect(context.Background(), mode.Target{ID: "3120"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	n.setLive(false)
	waitFor(t, "lapsed note", func() bool { return m.Status().Note == LinkLapsedNote(3120) })
	if ld := m.Status().LinkDown; len(ld) != 1 || ld[0].TG != 3120 || ld[0].Slot != 0 {
		t.Errorf("linkDown %+v, want TG 3120 on the default slot", ld)
	}
	n.setLive(true)
	waitFor(t, "note gone", func() bool { return m.Status().Note == "" })
	if ld := m.Status().LinkDown; ld != nil {
		t.Errorf("linkDown %+v after the relink", ld)
	}
	if got := targetID(m); got != "3120" {
		t.Errorf("target %q: the tune lapsed with its link", got)
	}
}

// The server's list downloaded after the mode started is taken up.
func TestIPSC3ServerRefresh(t *testing.T) {
	var mu sync.Mutex
	have := false
	env := mode.Env{Callsign: "N0CALL", IPSC3: func(host string) (mode.IPSC3Server, bool) {
		mu.Lock()
		defer mu.Unlock()
		if have && testIPSC3.HasHost(host) {
			return testIPSC3, true
		}
		return mode.IPSC3Server{}, false
	}}
	m, n, _ := startIPSC3Mode(t, env, ipsc3Vals(nil))
	if _, ok := m.IPSC3(); !ok {
		t.Fatal("no server")
	}
	mu.Lock()
	have = true
	mu.Unlock()
	m.refreshServer(time.Now().Add(time.Hour))
	if srv, _ := m.IPSC3(); len(srv.Talkgroups) != 3 {
		t.Fatalf("server %+v", srv)
	}
	n.mu.Lock()
	st := n.statics
	n.mu.Unlock()
	if !st.Has(2, 505) {
		t.Errorf("statics %+v after the refresh", st)
	}
}

// On both slots of a duplex hat a talkgroup named without a slot is tuned on
// its own slot on the server.
func TestIPSC3TalkgroupSlot(t *testing.T) {
	env := ipsc3Env(testIPSC3)
	env.RFBothSlots = true
	m, n, _ := startIPSC3Mode(t, env, ipsc3Vals(nil))
	if err := m.Connect(context.Background(), mode.Target{ID: "3120"}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.TG != 3120 || tu.Slot != 1 {
		t.Errorf("tune %+v, want TG 3120 on TS1", tu)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "3120", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.Slot != 2 {
		t.Errorf("tune %+v: the slot asked for was not kept", tu)
	}
}

// The mode list gives an IPSC3 connection the server's call channel as its
// static (not the saved statics, which IPSC3 ignores): TS2 on a simplex hat,
// its own slot on a duplex one. A plain DMR+ master is no IPSC3 server.
func TestIPSC3StaticsOf(t *testing.T) {
	env := mode.Env{IPSC3: func(host string) (mode.IPSC3Server, bool) {
		if host != "us.ipsc3.net" {
			return mode.IPSC3Server{}, false
		}
		return mode.IPSC3Server{ID: "ipsc3-us", Hosts: []string{"us.ipsc3.net"}, Talkgroups: []mode.IPSC3Talkgroup{{TG: 91, Slot: 1}, {TG: 3100, Slot: 1, Static: true}}}, true
	}}
	s := mode.Settings{Values: map[string]string{KeyDMRID: "1234567", KeyAddress: "us.ipsc3.net:62031", KeyStatics: "2:3120"}}
	srv, ok := IPSC3Of("dmr:us", env, s)
	if !ok {
		t.Fatal("no IPSC3 server for us.ipsc3.net")
	}
	if got := IPSC3Statics(srv, false); len(got) != 1 || got[0] != (Static{Slot: 2, TG: 3100}) {
		t.Errorf("simplex statics %v, want TG 3100 on TS2", got)
	}
	if got := IPSC3Statics(srv, true); len(got) != 1 || got[0] != (Static{Slot: 1, TG: 3100}) {
		t.Errorf("duplex statics %v, want TG 3100 on TS1", got)
	}
	s.Values[KeyAddress] = "192.0.2.10:62031"
	if _, ok := IPSC3Of("dmr:us", env, s); ok {
		t.Error("a plain DMR+ master is taken for IPSC3")
	}
}

// A linked talkgroup's status says when its link drops: not while a call
// holds it (voice in the last moment), the drop time once the call is over,
// nothing once it is down.
func TestIPSC3LinkUp(t *testing.T) {
	m, n, _ := startIPSC3Mode(t, ipsc3Env(testIPSC3), ipsc3Vals(nil))
	if err := m.Connect(context.Background(), mode.Target{ID: "3120"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune")
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	now := time.Now()
	n.setUntil(now.Add(90 * time.Second)) // voice at the check
	m.campCheck(now.Add(2 * time.Second))
	if lu := m.Status().LinkUp; len(lu) != 1 || lu[0].TG != 3120 || !lu[0].Until.IsZero() || lu[0].Seconds != 88 {
		t.Fatalf("linkUp %+v during a call, want TG 3120 held, 88 s", lu)
	}
	until := now.Add(60 * time.Second)
	n.setUntil(until)
	m.campCheck(now.Add(4 * time.Second))
	if lu := m.Status().LinkUp; len(lu) != 1 || !lu[0].Until.Equal(until.UTC().Truncate(time.Second)) {
		t.Fatalf("linkUp %+v after the call, want until %v", lu, until)
	}
	n.setLive(false)
	m.campCheck(now.Add(6 * time.Second))
	if st := m.Status(); st.LinkUp != nil || len(st.LinkDown) != 1 {
		t.Errorf("down link: linkUp %+v, linkDown %+v", st.LinkUp, st.LinkDown)
	}
}
