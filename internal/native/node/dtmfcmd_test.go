package node

import (
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

var dtmfFreq = map[byte][2]float64{
	'1': {697, 1209}, '2': {697, 1336}, '3': {697, 1477}, '4': {770, 1209}, '5': {770, 1336},
	'6': {770, 1477}, '7': {852, 1209}, '8': {852, 1336}, '9': {852, 1477}, '*': {941, 1209},
	'0': {941, 1336}, '#': {941, 1477},
}

// keyFrames injects a keypad press of d, then a gap, one frame per step.
func (g *rig) keyFrames(k byte, press, gap int) {
	fr := dtmfFreq[k]
	for i := 0; i < press; i++ {
		var f audio.Frame
		for j := range f {
			t := float64(i*audio.FrameSamples+j) / audio.SampleRate
			f[j] = int16(3000 * (math.Sin(2*math.Pi*fr[0]*t) + math.Sin(2*math.Pi*fr[1]*t)))
		}
		g.r.Inject(f)
		g.step(1)
	}
	for i := 0; i < gap; i++ {
		g.r.Inject(audio.Frame{})
		g.step(1)
	}
}

// dial presses each key of s (100 ms down, 60 ms up) with the carrier on.
func (g *rig) dial(s string) {
	for _, k := range []byte(s) {
		g.keyFrames(k, 5, 3)
	}
}

func (g *rig) voice(n int) {
	for i := 0; i < n; i++ {
		g.r.Inject(sineFrame(500, 3000, i))
		g.step(1)
	}
}

func (g *rig) unkey() { g.r.SetCarrier(false); g.step(3) }

func (g *rig) key() { g.r.SetCarrier(true); g.step(3) }

func (g *rig) waitActive(want string) bool {
	for i := 0; i < 200; i++ {
		if g.e.activeModeName() == want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func dtmfRig(t *testing.T, plan mode.DialPlan) *rig {
	t.Helper()
	cfg := quietConfig()
	cfg.DialPlan = plan
	cfg.Station.Active = &Selection{Mode: mode.AllStar}
	g := newRig(t, cfg)
	g.run(100 * time.Millisecond)
	return g
}

// *9004 and the end of the transmission switches to YSF (code 9004).
func TestDTMFSwitchesAtUnkey(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	g.key()
	g.dial("*9004")
	if got := g.e.activeModeName(); got != mode.AllStar {
		t.Fatalf("switched before the end of the command: %q", got)
	}
	g.unkey()
	if !g.waitActive(mode.YSF) {
		t.Fatalf("active %q, want ysf", g.e.activeModeName())
	}
}

// # ends the command before the unkey.
func TestDTMFSwitchesAtHash(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	g.key()
	g.dial("*9004#")
	if !g.waitActive(mode.YSF) {
		t.Fatalf("active %q, want ysf", g.e.activeModeName())
	}
	g.voice(5)
	g.unkey()
}

// The announcement is asked for once, and a switch to the active mode is
// silent.
func TestDTMFSwitchesOnce(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	var c counter
	c.hook(g.e)
	g.key()
	g.dial("*9004#")
	if !g.waitActive(mode.YSF) {
		t.Fatal("no switch")
	}
	g.unkey()
	g.key()
	g.dial("*9004#") // already active
	g.unkey()
	g.key()
	g.dial("*9004") // and at unkey too
	g.unkey()
	time.Sleep(100 * time.Millisecond)
	if n := c.names(); !sameNames(n, []string{mode.YSF}) {
		t.Errorf("announced %v, want [ysf] once", n)
	}
}

// The code's mode plays its name through the sound-chip radio.
func TestDTMFAnnounces(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	g.e.mu.Lock()
	g.e.cfg.DialPlan.Announce = nil
	g.e.mu.Unlock()
	g.key()
	g.dial("*9001#")
	if !g.waitActive(mode.BM) {
		t.Fatal("no switch")
	}
	g.unkey()
	// The clip is queued by the switch's goroutine, a moment after the mode
	// changes: step until it has played.
	for i := 0; i < 50 && len(g.r.Played()) == 0; i++ {
		g.run(time.Second)
		time.Sleep(10 * time.Millisecond)
	}
	if len(g.r.Played()) == 0 {
		t.Error("the mode name was not spoken")
	}
}

// A code that is no mode's, junk, and a switch that is turned off do nothing.
func TestDTMFIgnored(t *testing.T) {
	off := false
	for _, c := range []struct {
		name string
		plan mode.DialPlan
		keys string
	}{
		{"wrong code", mode.DialPlan{}, "*1234#"},
		{"no star", mode.DialPlan{}, "9004#"},
		{"letters", mode.DialPlan{}, "*90#04#"},
		{"too long", mode.DialPlan{}, "*900400000#"},
		{"off", mode.DialPlan{ModeSwitch: &off}, "*9004#"},
		{"own code", mode.DialPlan{Codes: map[string]uint32{mode.YSF: 9100}}, "*9004#"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := dtmfRig(t, c.plan)
			g.key()
			g.dial(c.keys)
			g.unkey()
			time.Sleep(50 * time.Millisecond)
			if got := g.e.activeModeName(); got != mode.AllStar {
				t.Errorf("active %q", got)
			}
		})
	}
	// The setting's own code works.
	g := dtmfRig(t, mode.DialPlan{Codes: map[string]uint32{mode.YSF: 9100}})
	g.key()
	g.dial("*9100#")
	if !g.waitActive(mode.YSF) {
		t.Errorf("custom code: active %q", g.e.activeModeName())
	}
}

// A new * starts over, and the buffer is clear after an unkey.
func TestDTMFRestartAndClear(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	g.key()
	g.dial("*90*9005#")
	if !g.waitActive(mode.NXDN) {
		t.Fatalf("restart: active %q", g.e.activeModeName())
	}
	g.unkey()
	g.key()
	g.dial("*90") // abandoned at unkey
	g.unkey()
	g.key()
	g.dial("04#") // no star: the old digits are gone
	g.unkey()
	time.Sleep(50 * time.Millisecond)
	if got := g.e.activeModeName(); got != mode.NXDN {
		t.Errorf("active %q", got)
	}
}

// Until the command ends the radio's audio is not sent to the network; before
// the star and after the command it is.
func TestDTMFMutesTheNetwork(t *testing.T) {
	g := dtmfRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.voice(10)
	before := len(f.Sent())
	if before < 8 {
		t.Fatalf("voice before the star was not sent: %d frames", before)
	}
	g.keyFrames('*', 5, 3)
	afterStar := len(f.Sent())
	if afterStar-before > 2 {
		t.Errorf("%d frames of the star went out, want at most 2", afterStar-before)
	}
	g.dial("90")
	g.voice(10)
	if n := len(f.Sent()); n != afterStar {
		t.Errorf("%d frames went out during the command", n-afterStar)
	}
	g.dial("0#") // not a command; it ends at #
	g.voice(10)
	if n := len(f.Sent()); n-afterStar < 8 {
		t.Errorf("audio after the command was held back: %d frames", n-afterStar)
	}
	g.unkey()
	// A muted command ended by the unkey frees the next transmission.
	g.key()
	g.keyFrames('*', 5, 3)
	g.unkey()
	g.key()
	n := len(f.Sent())
	g.voice(10)
	if len(f.Sent())-n < 8 {
		t.Error("the mute outlived the transmission")
	}
}

// connectedTo waits for mode n's fake to be connected to a target with id and
// reports whether it happened.
func (g *rig) connectedTo(n, id string) bool {
	for i := 0; i < 200; i++ {
		cs := g.fake(n).Connects()
		if len(cs) > 0 && cs[len(cs)-1].ID == id {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// dialOn runs the keys with the radio keyed and unkeys.
func (g *rig) dialOn(keys string) {
	g.key()
	g.dial(keys)
	g.unkey()
}

// quietRig is dtmfRig with the spoken mode name off, so the node never keys
// the radio while a test dials the next command.
func quietRig(t *testing.T, plan mode.DialPlan) *rig {
	t.Helper()
	plan.Announce = off()
	return dtmfRig(t, plan)
}

func TestDTMFDialModeCode(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.dialOn("*9004#")
	if !g.waitActive(mode.YSF) {
		t.Fatalf("active %q", g.e.activeModeName())
	}
}

func TestDTMFDialASLNode(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.dialOn("*1997#")
	if !g.connectedTo(mode.AllStar, "1997") {
		t.Fatalf("connects %+v", g.fake(mode.AllStar).Connects())
	}
	if got := g.e.activeModeName(); got != mode.AllStar {
		t.Errorf("active %q", got)
	}
}

func TestDTMFDialYSFReflector(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		if m == mode.YSF && ref == "12345" {
			return mode.Target{ID: "12345", Name: "Example"}, true
		}
		return mode.Target{}, false
	}
	g.dialOn("*9004#")
	if !g.waitActive(mode.YSF) {
		t.Fatal("no switch")
	}
	g.dialOn("*12345#")
	if !g.connectedTo(mode.YSF, "12345") {
		t.Fatalf("connects %+v", g.fake(mode.YSF).Connects())
	}
	n := len(g.fake(mode.YSF).Connects())
	g.dialOn("*99999#") // not in the list
	time.Sleep(50 * time.Millisecond)
	if len(g.fake(mode.YSF).Connects()) != n {
		t.Error("an unknown reflector was linked")
	}
}

func TestDTMFDialM17Lettered(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.e.o.ReflectorNames = func(m string) []string {
		if m == mode.M17 {
			return []string{"M17-XOR"}
		}
		return nil
	}
	g.dialOn("*9007#")
	if !g.waitActive(mode.M17) {
		t.Fatal("no switch")
	}
	g.dialOn("*96702#") // XOR is 967 on the keypad, module 02 is B
	if !g.connectedTo(mode.M17, "M17-XOR B") {
		t.Fatalf("connects %+v", g.fake(mode.M17).Connects())
	}
}

func TestDTMFDialTGOnBrandMeister(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.dialOn("*9001#")
	if !g.waitActive(mode.BM) {
		t.Fatal("no switch")
	}
	g.dialOn("*91#")
	if !g.connectedTo(mode.BM, "91") {
		t.Fatalf("connects %+v", g.fake(mode.BM).Connects())
	}
}

func TestDTMFUnlink(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	g.dialOn("*1997#")
	if !g.connectedTo(mode.AllStar, "1997") {
		t.Fatal("not linked")
	}
	g.dialOn("*4000#")
	for i := 0; i < 200; i++ {
		if _, _, d, _ := g.fake(mode.AllStar).Counts(); d > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("not unlinked")
}

// A number that is nobody's, a wrong width and a switch that is turned off do
// nothing.
func TestDTMFDialIgnored(t *testing.T) {
	off := false
	for _, c := range []struct {
		name string
		plan mode.DialPlan
		keys string
	}{
		{"unknown number", mode.DialPlan{}, "*5551212#"},
		{"too short ASL node", mode.DialPlan{}, "*199#"},
		{"too short ASL node, one digit", mode.DialPlan{}, "*7#"},
		{"off", mode.DialPlan{ModeSwitch: &off}, "*1997#"},
		{"off unlink", mode.DialPlan{ModeSwitch: &off}, "*4000#"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := quietRig(t, c.plan)
			g.dialOn(c.keys)
			time.Sleep(50 * time.Millisecond)
			f := g.fake(mode.AllStar)
			if cs := f.Connects(); len(cs) != 0 {
				t.Errorf("connects %+v", cs)
			}
			if _, _, d, _ := f.Counts(); d != 0 {
				t.Errorf("%d disconnects", d)
			}
			if got := g.e.activeModeName(); got != mode.AllStar {
				t.Errorf("active %q", got)
			}
		})
	}
}

func TestDTMFParse(t *testing.T) {
	p := mode.DialPlan{}
	for _, c := range []struct {
		active, digits string
		want           dtmfCmd
	}{
		{mode.AllStar, "9004", dtmfCmd{kind: dtmfSwitch, mode: mode.YSF}},
		{mode.AllStar, "4000", dtmfCmd{kind: dtmfUnlink}},
		{mode.AllStar, "1997", dtmfCmd{kind: dtmfLink, n: 1997}},
		{mode.AllStar, "001997", dtmfCmd{kind: dtmfLink, n: 1997}},
		{mode.AllStar, "1234567", dtmfCmd{}}, // more than 6 digits
		{mode.YSF, "12345", dtmfCmd{kind: dtmfLink, n: 12345}},
		{mode.YSF, "123456", dtmfCmd{}}, // more than 5 digits
		{mode.BM, "91", dtmfCmd{kind: dtmfLink, n: 91}},
		{mode.BM, "3125", dtmfCmd{kind: dtmfLink, n: 3125}},
		{mode.BM, "99999999", dtmfCmd{}}, // beyond 24 bits
		{mode.EchoTest, "12345", dtmfCmd{}},
		{"", "12345", dtmfCmd{}},
	} {
		if got := dtmfParse(p, c.active, c.digits); got != c.want {
			t.Errorf("%s *%s: %+v, want %+v", c.active, c.digits, got, c.want)
		}
	}
}

// A fast hand: tones of 3 frames (60 ms) with a gap of 0 or 1 frame, so a
// digit follows another with no full frame of silence between. *3125 must
// tune TG 3125, not lose a digit.
func TestDTMFDialFastKeys(t *testing.T) {
	for _, gap := range []int{0, 1} {
		g := quietRig(t, mode.DialPlan{})
		g.dialOn("*9001#")
		if !g.waitActive(mode.BM) {
			t.Fatal("no switch")
		}
		g.key()
		for _, k := range []byte("*3125#") {
			g.keyFrames(k, 3, gap)
		}
		g.unkey()
		if !g.connectedTo(mode.BM, "3125") {
			t.Fatalf("gap %d: connects %+v", gap, g.fake(mode.BM).Connects())
		}
	}
}

// silence injects n silent frames with the carrier on.
func (g *rig) silence(n int) {
	for i := 0; i < n; i++ {
		g.r.Inject(audio.Frame{})
		g.step(1)
	}
}

// nothingSent fails if the mode got a frame or the end of a transmission.
func nothingSent(t *testing.T, f interface {
	Sent() []audio.Frame
	Counts() (int, int, int, int)
}) {
	t.Helper()
	if n := len(f.Sent()); n != 0 {
		t.Errorf("%d frames reached the mode, want none", n)
	}
	if _, _, _, ends := f.Counts(); ends != 0 {
		t.Errorf("EndTx %d, want none", ends)
	}
}

// A transmission of only a command sends nothing: not the silence before
// the star, not the tones.
func TestDTMFOnlyCommandSendsNothing(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.silence(15) // the pause after keying
	g.dial("*9004#")
	g.silence(5)
	if !g.waitActive(mode.YSF) {
		t.Fatalf("active %q, want ysf", g.e.activeModeName())
	}
	g.unkey()
	nothingSent(t, f)
	nothingSent(t, g.fake(mode.YSF))
}

// A command ended by the unkey, with no #, sends nothing either.
func TestDTMFDialOnlyCommandSendsNothing(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.silence(15)
	g.dial("*91")
	g.unkey()
	nothingSent(t, f)
	if !g.waitActive(mode.AllStar) {
		t.Fatal("active mode changed")
	}
}

// Silence, then voice: sending starts at the first voice frame, and every
// voice frame arrives in order, the last ones before the end.
func TestRFLeadingSilenceSkipped(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.silence(15)
	for i := 0; i < 10; i++ {
		g.r.Inject(sineFrame(500, 3000+float64(i)*100, 0))
		g.step(1)
	}
	if n := len(f.Sent()); n != 8 {
		t.Errorf("%d frames sent while keyed, want 8 (2 held)", n)
	}
	g.silence(3) // a pause in the middle goes through
	g.unkey()
	sent := f.Sent()
	if len(sent) != 13 {
		t.Fatalf("%d frames sent, want 10 voice and 3 silent", len(sent))
	}
	for i := 0; i < 10; i++ {
		want := sineFrame(500, 3000+float64(i)*100, 0)
		if sent[i][5] < want[5]-2 || sent[i][5] > want[5]+2 {
			t.Errorf("frame %d out of order or altered: %d, want about %d", i, sent[i][5], want[5])
		}
	}
	if _, _, _, ends := f.Counts(); ends != 1 {
		t.Errorf("EndTx %d, want 1", ends)
	}
}

// Voice, then a command in the middle: the voice before arrives, nothing of
// the star and after.
func TestDTMFMidTransmissionDropsStar(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.voice(10)
	g.keyFrames('*', 5, 3)
	g.dial("90")
	g.voice(10)
	g.unkey()
	// The star's first frame pushes out the voice before it; the 2 frames
	// held when the star is recognized (the star's and the last voice
	// frame) are dropped.
	if n := len(f.Sent()); n != 9 {
		t.Errorf("%d frames sent, want the 9 of voice before the star", n)
	}
	for i, fr := range f.Sent() {
		if fr[5] == 0 {
			t.Errorf("frame %d is not voice", i)
		}
	}
}

// A kerchunk (key, silence, unkey) sends nothing.
func TestRFKerchunkSendsNothing(t *testing.T) {
	g := quietRig(t, mode.DialPlan{})
	f := g.fake(mode.AllStar)
	g.key()
	g.silence(30)
	g.unkey()
	nothingSent(t, f)
}
