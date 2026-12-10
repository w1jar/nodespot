package node

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// vocEngine is a Split (or Duplex) hat engine with the main vocoder at addr
// and the second copy's runtime file at file.
func vocEngine(t *testing.T, split bool, addr, file string) (*Engine, *lockedBuf) {
	t.Helper()
	cfg := quietConfig()
	cfg.Station.Advanced.MD380 = addr
	cfg.Station.Advanced.MD380TimeoutMS = 200
	mc := &MMDVMConfig{Split: split, RXFreqHz: 441000000, TXFreqHz: 446000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	buf := &lockedBuf{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: &tapRF{slotRF: slotRF{slots: []int{1, 2}}},
		Now: time.Now, Vocoder2File: file, Log: slog.New(slog.NewTextHandler(buf, nil)),
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return nil, os.ErrNotExist }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, buf
}

func decodeOn(t *testing.T, e *Engine, slot int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := e.vocoderFor(slot).Decode(ctx, [vocoder.AMBEBytes]byte{1, 2, 3}); err != nil {
		t.Fatalf("decode on slot %d: %v", slot, err)
	}
}

func TestSecondVocoderPickedBySlot(t *testing.T) {
	old := voc2Recheck
	voc2Recheck = 20 * time.Millisecond
	t.Cleanup(func() { voc2Recheck = old })
	f1, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer f1.Close()
	f2, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	file := filepath.Join(t.TempDir(), "vocoder2")
	e, logs := vocEngine(t, true, f1.Addr(), file)

	hatWait(t, "the startup probe", func() bool { return f1.Requests() > 0 })
	// No file yet: TS1 shares the main copy, and the fallback is logged once.
	b1, b2 := f1.Requests(), f2.Requests()
	decodeOn(t, e, 1)
	time.Sleep(30 * time.Millisecond)
	decodeOn(t, e, 1)
	if f1.Requests() != b1+2 || f2.Requests() != b2 {
		t.Fatalf("no file: main %d->%d second %d->%d", b1, f1.Requests(), b2, f2.Requests())
	}
	// The copy comes up later: TS1 picks it up, TS2 stays on the main one.
	if err := os.WriteFile(file, []byte(f2.Addr()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	b1, b2 = f1.Requests(), f2.Requests()
	decodeOn(t, e, 1)
	decodeOn(t, e, 2)
	if f1.Requests() != b1+1 || f2.Requests() != b2+1 {
		t.Fatalf("with file: main %d->%d second %d->%d", b1, f1.Requests(), b2, f2.Requests())
	}
	// The file goes away (copy stopped): back to the main copy, no second warning.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	b1, b2 = f1.Requests(), f2.Requests()
	decodeOn(t, e, 1)
	if f1.Requests() != b1+1 || f2.Requests() != b2 {
		t.Fatalf("file removed: main %d->%d second %d->%d", b1, f1.Requests(), b2, f2.Requests())
	}
	if n := strings.Count(logs.String(), "second vocoder copy is not running"); n != 1 {
		t.Errorf("fallback logged %d times, want once:\n%s", n, logs.String())
	}
}

// A duplex hat without Split uses the second copy too: TS1 decodes on it,
// TS2 stays on the main copy.
func TestSecondVocoderUsedOnDuplexHat(t *testing.T) {
	f1, _ := fake.New("127.0.0.1:0")
	defer f1.Close()
	f2, _ := fake.New("127.0.0.1:0")
	defer f2.Close()
	file := filepath.Join(t.TempDir(), "vocoder2")
	if err := os.WriteFile(file, []byte(f2.Addr()), 0o644); err != nil {
		t.Fatal(err)
	}
	e, _ := vocEngine(t, false, f1.Addr(), file)
	if e.splitOn() || !e.duplexHat() {
		t.Fatalf("split %v duplex %v", e.splitOn(), e.duplexHat())
	}
	hatWait(t, "the startup probe", func() bool { return f1.Requests() > 0 })
	b1, b2 := f1.Requests(), f2.Requests()
	decodeOn(t, e, 1)
	if f2.Requests() != b2+1 || f1.Requests() != b1 {
		t.Errorf("TS1: main %d->%d second %d->%d", b1, f1.Requests(), b2, f2.Requests())
	}
	b1, b2 = f1.Requests(), f2.Requests()
	decodeOn(t, e, 2)
	if f1.Requests() != b1+1 || f2.Requests() != b2 {
		t.Errorf("TS2: main %d->%d second %d->%d", b1, f1.Requests(), b2, f2.Requests())
	}
	if e.vocoderKey(1) != f2.Addr() || e.vocoderKey(2) != "" {
		t.Errorf("keys %q %q", e.vocoderKey(1), e.vocoderKey(2))
	}
}

// A dead second copy backs off its own slot only.
func TestSecondVocoderBackoffPerCopy(t *testing.T) {
	f1, _ := fake.New("127.0.0.1:0")
	defer f1.Close()
	f2, _ := fake.New("127.0.0.1:0")
	file := filepath.Join(t.TempDir(), "vocoder2")
	if err := os.WriteFile(file, []byte(f2.Addr()), 0o644); err != nil {
		t.Fatal(err)
	}
	e, _ := vocEngine(t, true, f1.Addr(), file)
	f2.Close() // nothing listens: every decode fails at once
	m := e.hatLvl
	if m == nil {
		t.Fatal("no hat meter")
	}
	ctx := context.Background()
	frame := [vocoder.AMBEBytes]byte{1, 2, 3}
	now := time.Now()
	for i := 0; i < hatFailLimit; i++ {
		if _, ok := m.decode(ctx, 1, frame, now); ok {
			t.Fatalf("decode %d on the dead copy worked", i)
		}
	}
	if m.backoffFor(e.vocoderKey(1)).downUntil.Load() == 0 {
		t.Fatal("the second copy did not back off")
	}
	if _, ok := m.decode(ctx, 2, frame, now); !ok {
		t.Error("TS2 decode was backed off by the dead second copy")
	}
	if m.downUntil.Load() != 0 {
		t.Error("the main copy's backoff was set")
	}
}
