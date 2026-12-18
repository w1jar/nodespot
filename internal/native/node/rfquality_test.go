package node

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

func TestHeardSetRF(t *testing.T) {
	var h heardLog
	t0 := time.Unix(1000, 0)
	h.start("DMR", mode.Talker{Callsign: "N0CALL", ID: 3100001, Via: "rf", Since: t0.Add(40 * time.Millisecond)})
	h.end("DMR", t0.Add(5*time.Second))
	h.start("DMR", mode.Talker{Callsign: "N0CALL", ID: 3100001, Since: t0.Add(6 * time.Second)}) // from the network
	h.end("DMR", t0.Add(8*time.Second))

	if _, ok := h.setRF(3100002, t0, radio.RFQuality{}); ok {
		t.Error("another ID matched")
	}
	if _, ok := h.setRF(3100001, t0.Add(-10*time.Second), radio.RFQuality{}); ok {
		t.Error("a call long before matched")
	}
	r, ok := h.setRF(3100001, t0, radio.RFQuality{Bursts: 70, BER: 0.008, Loss: 0.02})
	if !ok || r.Callsign != "N0CALL" || r.Via != "rf" || r.BER == nil || *r.BER != 0.008 || *r.Loss != 0.02 {
		t.Fatalf("row %+v %v", r, ok)
	}
	l := h.list(0)
	if l[0].BER != nil || l[1].BER == nil {
		t.Errorf("BER on the wrong row: %+v", l)
	}
}

func TestRFCallLine(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := radio.RXCall{Src: 3100001, Dst: 91, Since: t0, End: t0.Add(4200 * time.Millisecond)}
	q := radio.RFQuality{Bursts: 70, BER: 0.008, Loss: 0}
	if got, want := rfCallLine("N0CALL", c, q), "RF call from N0CALL to TG 91: 4.2 s, BER 0.8 %, loss 0.0 %"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	c.Private, c.Dst = true, 3100002
	if got, want := rfCallLine("3100001", c, q), "RF call from 3100001 to 3100002: 4.2 s, BER 0.8 %, loss 0.0 %"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// The hat's RF call: its live quality is in the status and published once a
// second; when it ends, its Last heard row gets the BER and loss and an
// event says so.
func TestHatRFQuality(t *testing.T) {
	m := &testModem{}
	e := mmdvmEngine(t, m, nil)
	ev, stop := e.Subscribe()
	defer stop()
	t0 := time.Unix(1000, 0)
	q := &radio.RFQuality{Bursts: 20, BER: 0.01, Loss: 0.05}
	m.mu.Lock()
	m.st = radio.ModemStatus{Open: true, RXCall: &radio.RXCall{Slot: 2, Src: 3100001, Dst: 91, Since: t0, Quality: q}}
	m.mu.Unlock()
	e.heard.start("DMR", mode.Talker{Callsign: "N0CALL", ID: 3100001, Via: "rf", Since: t0.Add(20 * time.Millisecond)})
	if r := e.Status().Radio.RFQuality; r == nil || *r != *q {
		t.Errorf("live quality %+v", r)
	}
	kinds := func() (n int, call bool) {
		for {
			select {
			case x := <-ev:
				if x.Kind == EventRFQuality {
					n++
					call = call || x.Text == "call"
				}
			default:
				return
			}
		}
	}
	e.stepHat(t0.Add(time.Second))
	e.stepHat(t0.Add(1500 * time.Millisecond))
	if n, call := kinds(); n != 1 || call {
		t.Errorf("%d quality events (call %v) in half a second, want 1", n, call)
	}
	e.heard.end("DMR", t0.Add(3*time.Second))
	m.mu.Lock()
	m.st = radio.ModemStatus{Open: true, LastRXCall: &radio.RXCall{Slot: 2, Src: 3100001, Dst: 91, Since: t0, End: t0.Add(3 * time.Second), Quality: q}}
	m.mu.Unlock()
	e.stepHat(t0.Add(3 * time.Second))
	e.stepHat(t0.Add(4 * time.Second)) // the same call: handled once
	if n, call := kinds(); n != 1 || !call {
		t.Errorf("%d events (call %v) at the end, want one call", n, call)
	}
	if r := e.Status().Radio.RFQuality; r != nil {
		t.Errorf("live quality after the call: %+v", r)
	}
	h := e.Heard(1)
	if len(h) != 1 || h[0].BER == nil || *h[0].BER != 0.01 || *h[0].Loss != 0.05 {
		t.Errorf("heard %+v", h)
	}
	mi := e.ModemInfo()
	if l := mi.LastRXCall; l == nil || l.Quality == nil || l.Quality.BER != 0.01 || !l.End.Equal(t0.Add(3*time.Second)) {
		t.Errorf("modem info last call %+v", l)
	}
}
