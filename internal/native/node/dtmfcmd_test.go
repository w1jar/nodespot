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
	g.run(2 * time.Second)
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
	g.dial("99#") // 9099: not a mode; the command ends at #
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
