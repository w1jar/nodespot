package node

import (
	"os"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// DefaultVocoder2File is where the root helper writes the address of the
// second vocoder copy it started for Split or a duplex hat ("127.0.0.1:<port>"). The node
// only reads it.
const DefaultVocoder2File = "/run/nodespot/vocoder2"

// voc2Recheck is how often the file is read again (a copy that comes up
// after the switch is used within this time).
var voc2Recheck = 3 * time.Second

// voc2State is the second copy's client. Guarded by Engine.ambeMu.
type voc2State struct {
	own     *vocoder.MD380
	addr    string    // the address own talks to, "" while the file is missing
	checked time.Time // the last read of the file
	warned  bool      // the fallback was logged in this session (a Split or duplex one)
}

// useVoc2 reports whether TS1 should decode on the second copy: in Split or
// on a duplex hat, where each timeslot needs its own stateful decoder.
func (e *Engine) useVoc2() bool { return e.duplexHat() || e.splitOn() }

// vocoderFor is the vocoder client for calls on slot: in Split or on a
// duplex hat, TS1 uses the second copy when it runs, and the AMBE chip is
// pinned to the timeslot whose call uses it (pinnedAMBE); every other call
// uses the shared client.
func (e *Engine) vocoderFor(slot int) vocoder.AMBE {
	if hw := e.hwOf(); hw != nil {
		if e.useVoc2() {
			return pinnedAMBE{e: e, c: hw, slot: slot}
		}
		return hw
	}
	v, _ := e.vocoderAt(slot)
	return v
}

// vocoderAt is the vocoder client for calls on slot, with its key: "" for
// the shared one, else the second copy's address. The hat leveler keeps one
// backoff per key. The AMBE chip is returned as it is, without taking the
// pin: the leveler only measures, so it asks pinTake first and never takes it.
func (e *Engine) vocoderAt(slot int) (vocoder.AMBE, string) {
	if hw := e.hwOf(); hw != nil {
		return hw, ""
	}
	if e.o.AMBE != nil || slot != 1 || !e.useVoc2() {
		return e.ambeVocoder(), ""
	}
	e.mu.Lock()
	a := e.cfg.Station.Advanced
	e.mu.Unlock()
	timeout := time.Duration(a.MD380TimeoutMS) * time.Millisecond
	now := e.now()
	e.ambeMu.Lock()
	s := &e.voc2
	if s.checked.IsZero() || now.Sub(s.checked) >= voc2Recheck {
		s.checked = now
		addr := readVocoder2(e.o.Vocoder2File)
		switch {
		case addr == "":
			if s.own != nil {
				_ = s.own.Close()
				s.own = nil
			}
			if !s.warned {
				s.warned = true
				e.log.Warn("second vocoder copy is not running, TS1 shares the main copy")
			}
		case s.own == nil:
			s.own = vocoder.NewMD380(addr, timeout)
			e.log.Info("TS1 uses the second vocoder copy", "addr", addr)
		default:
			s.own.Reconfigure(addr, timeout)
			if addr != s.addr {
				e.log.Info("TS1 uses the second vocoder copy", "addr", addr)
			}
		}
		s.addr = addr
	}
	own, addr := s.own, s.addr
	e.ambeMu.Unlock()
	if own == nil {
		return e.ambeVocoder(), ""
	}
	return own, addr
}

// vocoderKey is the key vocoderAt last picked for slot, without reading the
// file or taking the engine's lock (the leveler asks it from the RF loop).
func (e *Engine) vocoderKey(slot int) string {
	if e.o.AMBE != nil || slot != 1 {
		return ""
	}
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.voc2.own == nil || e.ambeHW != nil {
		return ""
	}
	return e.voc2.addr
}

// resetVocoder2 closes the second client and starts a new session (the
// fallback is logged again). Called when Split turns on or off; on a duplex
// hat the copy is wanted either way and is simply picked up again.
func (e *Engine) resetVocoder2() {
	e.ambeMu.Lock()
	own := e.voc2.own
	e.voc2 = voc2State{}
	e.ambeMu.Unlock()
	if own != nil {
		_ = own.Close()
	}
}

// readVocoder2 is the address in the runtime file, "" when it is missing or
// unreadable.
func readVocoder2(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
