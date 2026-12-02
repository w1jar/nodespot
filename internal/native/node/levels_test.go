package node

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
)

func TestPathFor(t *testing.T) {
	for _, c := range []struct {
		mode, codec string
		want        LevelPath
	}{
		{mode.BM, "", PathVocoder},
		{mode.DMR, "", PathVocoder},
		{mode.TGIF, "", PathVocoder},
		{mode.YSF, "", PathVocoder},
		{mode.NXDN, "", PathVocoder},
		{mode.P25, "", PathVocoder},
		{mode.M17, "", PathVocoder},
		{mode.AllStar, "", PathAnalog},
		{mode.EchoLink, "", PathEchoLink},
		{mode.EchoTest, echotest.CodecPlain, PathAnalog},
		{mode.EchoTest, echotest.CodecULaw, PathAnalog},
		{mode.EchoTest, echotest.CodecAMBE, PathVocoder},
		{mode.EchoTest, echotest.CodecIMBE, PathVocoder},
		{mode.EchoTest, echotest.CodecCodec2, PathVocoder},
		{mode.EchoTest, echotest.CodecGSM, PathEchoLink},
		{mode.AllStar, echotest.CodecAMBE, PathAnalog}, // the codec is the Parrot's alone
		{"", "", PathAnalog},
		{mode.RFOnly, "", PathAnalog},
	} {
		if got := PathFor(c.mode, c.codec); got != c.want {
			t.Errorf("PathFor(%q, %q) = %s, want %s", c.mode, c.codec, got, c.want)
		}
	}
}

func TestAdvancedLevels(t *testing.T) {
	for _, c := range []struct {
		name         string
		adv          Advanced
		path         LevelPath
		rx, tx       float64
		rxOvr, txOvr bool
	}{
		{"unset vocoder", Advanced{}, PathVocoder, -25, -25, false, false},
		{"unset analog", Advanced{}, PathAnalog, -22, -25, false, false},
		{"unset echolink", Advanced{}, PathEchoLink, -22, -25, false, false},
		{"offsets", Advanced{RxLevelDB: 3, TxLevelDB: -2}, PathVocoder, -22, -27, false, false},
		{"offsets analog", Advanced{RxLevelDB: -6, TxLevelDB: 6}, PathAnalog, -28, -19, false, false},
		{"old rx target overrides, offset ignored", Advanced{RxAGCTarget: -25, RxLevelDB: 4}, PathAnalog, -25, -25, true, false},
		{"old tx target overrides", Advanced{TxAGCTarget: -20, TxLevelDB: -3, RxLevelDB: 1}, PathVocoder, -24, -20, false, true},
		{"both old targets", Advanced{RxAGCTarget: -30, TxAGCTarget: -12}, PathEchoLink, -30, -12, true, true},
		{"clamped low", Advanced{RxAGCTarget: -40, TxLevelDB: -6}, PathAnalog, -40, -31, true, false},
		{"offset clamp is at the AGC's range", Advanced{TxLevelDB: 6}, PathVocoder, -25, -19, false, false},
	} {
		l := c.adv.Levels(c.path)
		if l.Path != c.path || l.RxTargetDb != c.rx || l.TxTargetDb != c.tx || l.RxOverride != c.rxOvr || l.TxOverride != c.txOvr {
			t.Errorf("%s: %+v, want rx %v tx %v override %v/%v", c.name, l, c.rx, c.tx, c.rxOvr, c.txOvr)
		}
		rx, tx, modeOn, radioOn := c.adv.AGC(c.path)
		if rx.TargetDb != c.rx || tx.TargetDb != c.tx || rx.MaxGainDb != DefaultAGCMaxDb || !modeOn || !radioOn {
			t.Errorf("%s: AGC rx %+v tx %+v", c.name, rx, tx)
		}
	}
	// The result is always inside the AGC's range, even for a bad config.
	l := Advanced{RxLevelDB: 100, TxLevelDB: -100}.Levels(PathVocoder)
	if l.RxTargetDb != -6 || l.TxTargetDb != -40 {
		t.Errorf("unclamped: %+v", l)
	}
	// agcMaxDb is unchanged.
	if rx, _, _, _ := (Advanced{AGCMax: 10}).AGC(PathVocoder); rx.MaxGainDb != 10 {
		t.Errorf("max gain %+v", rx)
	}
}

func TestLevelOffsetValidateAndRoundTrip(t *testing.T) {
	var c Config
	for _, v := range []float64{-6, 0, 6, 1} {
		c.Station.Advanced = Advanced{RxLevelDB: v, TxLevelDB: -v}
		if err := c.Validate(); err != nil {
			t.Errorf("%v: %v", v, err)
		}
	}
	for _, v := range []float64{-6.5, 7, 100, math.NaN()} {
		for i, a := range []Advanced{{RxLevelDB: v}, {TxLevelDB: v}} {
			c.Station.Advanced = a
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "level of") {
				t.Errorf("%v (%d): error %v", v, i, err)
			}
		}
	}
	// Written as rxLevelDb and txLevelDb, omitted at 0, read back the same.
	b, err := json.Marshal(Advanced{RxLevelDB: -2, TxLevelDB: 3})
	if err != nil || !strings.Contains(string(b), `"rxLevelDb":-2`) || !strings.Contains(string(b), `"txLevelDb":3`) {
		t.Fatalf("%s %v", b, err)
	}
	var back Advanced
	if err := json.Unmarshal(b, &back); err != nil || back.RxLevelDB != -2 || back.TxLevelDB != 3 {
		t.Fatalf("%+v %v", back, err)
	}
	if b, _ := json.Marshal(Advanced{}); strings.Contains(string(b), "Level") {
		t.Fatalf("zero offsets written: %s", b)
	}
	// An old config with a target still loads, and its target wins.
	var old Advanced
	if err := json.Unmarshal([]byte(`{"agcTargetDb":-25}`), &old); err != nil {
		t.Fatal(err)
	}
	if l := old.Levels(PathAnalog); l.RxTargetDb != -25 || !l.RxOverride || !l.TxOverride {
		t.Fatalf("%+v", l)
	}
}

// The targets follow the active mode, frame by frame.
func TestStepAGCFollowsMode(t *testing.T) {
	cfg := quietConfig()
	cfg.Station.Advanced.RadioAGC = bp(true)
	g := newRig(t, cfg)
	// A sine at -33 dBFS RMS needs 8 to 11 dB: inside the AGC's reach.
	talk := func() float64 {
		g.r.SetCarrier(true)
		for i := 0; i < 400; i++ {
			g.r.Inject(sineFrame(500, 1000, i))
			g.step(1)
		}
		g.r.SetCarrier(false)
		g.step(3)
		sum := g.e.Status().Radio.LastRx
		if sum == nil {
			t.Fatal("no summary")
		}
		// The AGC settles within a second or so: the last summary's output
		// level is a mean over 8 s, so compare gains instead.
		return sum.AGCGainDb
	}
	g.sel(mode.BM, nil)
	if l := g.e.LevelsNow(); l.Path != PathVocoder || l.RxTargetDb != -25 || l.TxTargetDb != -25 {
		t.Fatalf("BM levels %+v", l)
	}
	gv := talk()
	g.sel(mode.AllStar, nil)
	if l := g.e.LevelsNow(); l.Path != PathAnalog || l.RxTargetDb != -22 {
		t.Fatalf("AllStar levels %+v", l)
	}
	ga := talk()
	if d := ga - gv; d < 2.5 || d > 3.5 {
		t.Errorf("analog gain %.2f dB, vocoder %.2f: the targets are 3 dB apart", ga, gv)
	}
	if lv := g.e.InputLevel().Levels; lv == nil || lv.Path != PathAnalog {
		t.Errorf("input level levels %+v", lv)
	}
}

// The bridge's radio to network target follows the mode's path too.
func TestBridgeLevelsFollowPath(t *testing.T) {
	c := &Config{}
	c.Station.Advanced = Advanced{RxLevelDB: 2}
	for path, want := range map[LevelPath]float64{PathVocoder: -23, PathAnalog: -20, PathEchoLink: -20} {
		if l := bridgeLevels(paramsFor(c, false), path); l.FromRadioParams.TargetDb != want || l.ToRadioParams.TargetDb != -25 {
			t.Errorf("%s: levels %+v", path, l)
		}
	}
}
