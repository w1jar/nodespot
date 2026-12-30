package node

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
	"github.com/w1jar/nodespot/internal/native/radio"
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
		{mode.DStar, "", PathVocoder},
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
		if l := bridgeLevels(paramsFor(c, radio.Interface{}), path, ""); l.FromRadioParams.TargetDb != want || l.ToRadioParams.TargetDb != -25 {
			t.Errorf("%s: levels %+v", path, l)
		}
	}
}

func TestLevelTrimTargets(t *testing.T) {
	a := Advanced{RxLevelDB: 1, LevelTrimDB: map[string]float64{CodecAMBE: 3, CodecULaw: -2}}
	// The trim is added to the path's target and the level offset, per codec.
	if l := a.LevelsFor(PathVocoder, CodecAMBE); l.RxTargetDb != -25+1+3 || l.RxTrimDb != 3 {
		t.Errorf("AMBE %+v", l)
	}
	if l := a.LevelsFor(PathVocoder, CodecIMBE); l.RxTargetDb != -24 || l.RxTrimDb != 0 {
		t.Errorf("IMBE has no trim: %+v", l)
	}
	if l := a.LevelsFor(PathAnalog, CodecULaw); l.RxTargetDb != -22+1-2 {
		t.Errorf("ulaw %+v", l)
	}
	if l := a.Levels(PathVocoder); l.RxTargetDb != -24 {
		t.Errorf("no codec: %+v", l)
	}
	rx, _, _, _ := a.AGCFor(PathVocoder, CodecAMBE)
	if rx.TargetDb != -21 {
		t.Errorf("AGC target %v", rx.TargetDb)
	}
	// A target set on the Audio tab wins, trim and all.
	a.RxAGCTarget = -18
	if l := a.LevelsFor(PathVocoder, CodecAMBE); l.RxTargetDb != -18 || l.RxTrimDb != 0 || !l.RxOverride {
		t.Errorf("override %+v", l)
	}
	// The sum stays inside the AGC's range.
	a = Advanced{RxLevelDB: 6, LevelTrimDB: map[string]float64{CodecULaw: 6}}
	if l := a.LevelsFor(PathAnalog, CodecULaw); l.RxTargetDb != -10 {
		t.Errorf("%+v", l)
	}
}

func TestCodecFor(t *testing.T) {
	for name, want := range map[string]string{mode.BM: CodecAMBE, mode.YSF: CodecAMBE, mode.NXDN: CodecAMBE,
		mode.P25: CodecIMBE, mode.M17: CodecCodec2, mode.EchoLink: CodecGSM, mode.AllStar: CodecULaw, mode.DStar: "", "": ""} {
		if got := CodecFor(name, ""); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if CodecFor(mode.EchoTest, "ambe") != CodecAMBE || CodecFor(mode.EchoTest, "plain") != "" {
		t.Error("the Parrot follows its codec setting")
	}
}

func TestLevelTrimValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		trim map[string]float64
		ok   bool
	}{
		"empty":         {nil, true},
		"in range":      {map[string]float64{CodecAMBE: 6, CodecGSM: -6, CodecULaw: 1.5}, true},
		"too high":      {map[string]float64{CodecAMBE: 6.5}, false},
		"too low":       {map[string]float64{CodecCodec2: -7}, false},
		"unknown codec": {map[string]float64{"plain": 1}, false},
		"NaN":           {map[string]float64{CodecAMBE: math.NaN()}, false},
	} {
		c := quietConfig()
		c.Station.Advanced.LevelTrimDB = tc.trim
		c.Modes = nil
		err := c.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Trims that do nothing are not kept, and the key is left out of the file.
	c := quietConfig()
	c.Station.Advanced.LevelTrimDB = map[string]float64{CodecAMBE: 0}
	c.Normalize()
	b, err := json.Marshal(c.Station.Advanced)
	if err != nil || strings.Contains(string(b), "levelTrimDb") {
		t.Errorf("empty trim written: %s %v", b, err)
	}
	c.Station.Advanced.LevelTrimDB = map[string]float64{CodecAMBE: 1.5}
	b, _ = json.Marshal(c.Station.Advanced)
	if !strings.Contains(string(b), `"levelTrimDb":{"ambe":1.5}`) {
		t.Errorf("trim not written: %s", b)
	}
}
