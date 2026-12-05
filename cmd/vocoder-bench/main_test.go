package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// fakeVocoder answers like the vocoder: 320 bytes in gets 7 back, 7 in gets
// 320 back, after delay.
func fakeVocoder(t *testing.T, delay time.Duration) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			size := 7
			if n == 7 {
				size = 320
			}
			go func() {
				time.Sleep(delay)
				pc.WriteTo(make([]byte, size), from)
			}()
		}
	}()
	return pc.LocalAddr().String()
}

func TestPercentileAndSummarize(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	if got := percentile(d, 50); got != 50*time.Millisecond {
		t.Errorf("p50 = %v", got)
	}
	if got := percentile(d, 99); got != 99*time.Millisecond {
		t.Errorf("p99 = %v", got)
	}
	if percentile(nil, 99) != 0 {
		t.Error("empty percentile")
	}
	r := summarize([]sample{{lat: d, timeouts: 10, missed: 90}}, 10*time.Second)
	if r.over != 80 || r.requests != 110 || r.mx != 100*time.Millisecond || r.reqPerSec != 10 {
		t.Errorf("summarize = %+v", r)
	}
	if r.metPct != 10 { // 20 met of 200 slots
		t.Errorf("metPct = %v", r.metPct)
	}
	if r.ok() {
		t.Error("slow row passed")
	}
}

func TestPaceSkipsLateSlots(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	calls, missed := 0, 0
	pace(ctx, 20*time.Millisecond, func(slot, m int) {
		calls++
		missed += m
		time.Sleep(50 * time.Millisecond) // 2 slots late each time
	})
	if calls < 5 || calls > 9 || missed < 8 {
		t.Errorf("calls=%d missed=%d", calls, missed)
	}
	// On time: nothing missed, about 1 call per 20 ms.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 210*time.Millisecond)
	defer cancel2()
	calls, missed = 0, 0
	pace(ctx2, 20*time.Millisecond, func(slot, m int) { calls++; missed += m })
	if calls < 9 || calls > 11 || missed != 0 {
		t.Errorf("on time: calls=%d missed=%d", calls, missed)
	}
}

func TestRunStepFake(t *testing.T) {
	pcm := synth(10)
	for _, pattern := range []string{"encode", "decode", "mixed"} {
		addr := fakeVocoder(t, 0)
		ambe, err := preflight(addr, 0, pcm)
		if err != nil || len(ambe) == 0 {
			t.Fatalf("preflight: %v", err)
		}
		r, _ := runStep(addr, 0, pattern, 2, 100*time.Millisecond, 600*time.Millisecond, pcm, ambe, 0)
		if !r.ok() || r.timeouts != 0 || r.errs != 0 || r.reqPerSec < 60 {
			t.Errorf("%s: %+v", pattern, r)
		}
	}
	// A slow server misses the budget.
	addr := fakeVocoder(t, 30*time.Millisecond)
	ambe := [][vocoder.AMBEBytes]byte{vocoder.SilenceAMBE}
	r, cpu := runStep(addr, 200*time.Millisecond, "decode", 1, 100*time.Millisecond, 600*time.Millisecond, pcm, ambe, 0)
	if r.ok() || r.over == 0 || r.p99 < 30*time.Millisecond || cpu != "n/a" {
		t.Errorf("slow: %+v cpu=%s", r, cpu)
	}
}

func TestPreflightNoAnswer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0") // nobody reads
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if _, err := preflight(pc.LocalAddr().String(), 20*time.Millisecond, synth(5)); err == nil {
		t.Error("expected an error")
	}
}

func TestSynthAndCPU(t *testing.T) {
	f := synth(3)
	nz := 0
	for _, s := range f[1] {
		if s != 0 {
			nz++
		}
	}
	if nz < 100 {
		t.Error("synth is silent")
	}
	if _, ok := cpuTicks(0); ok {
		t.Error("pid 0 readable")
	}
	if _, ok := cpuTicks(1 << 30); ok {
		t.Error("bogus pid readable")
	}
}
