package node

import (
	"bytes"
	"testing"

	"github.com/w1jar/nodespot/internal/native/audio"
)

func TestAudioFrameEncoding(t *testing.T) {
	var f audio.Frame
	for i := range f {
		f[i] = int16(i*200 - 16000)
	}
	f[0], f[1] = -32768, 32767
	b := AppendAudioFrame(nil, 2, &f)
	if len(b) != AudioHeaderLen+AudioFrameLen || b[0] != AudioRX || b[1] != 2 || b[2] != 0x40 || b[3] != 0x01 {
		t.Fatalf("header % x, len %d", b[:4], len(b))
	}
	typ, slot, p, err := ReadAudioMessage(bytes.NewReader(b), nil)
	if err != nil || typ != AudioRX || slot != 2 {
		t.Fatalf("read: %v %d %d", err, typ, slot)
	}
	got, err := DecodeAudioFrame(p)
	if err != nil || got != f {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := DecodeAudioFrame(p[:10]); err == nil {
		t.Fatal("short payload accepted")
	}
	if _, _, _, err := ReadAudioMessage(bytes.NewReader([]byte{1, 0, 0xff, 0xff}), nil); err == nil {
		t.Fatal("oversized message accepted")
	}
	if _, _, _, err := ReadAudioMessage(bytes.NewReader(b[:100]), nil); err == nil {
		t.Fatal("truncated message accepted")
	}
}

func TestListenFanOut(t *testing.T) {
	var h ListenHub
	var f audio.Frame
	f[0] = 7
	h.Publish(1, &f) // nobody listens: nothing happens
	a, ok := h.Add()
	b, _ := h.Add()
	if !ok || !h.Active() {
		t.Fatal("add")
	}
	h.Publish(2, &f)
	for _, l := range []*Listener{a, b} {
		got := <-l.C
		if got.Slot != 2 || got.PCM[0] != 7 {
			t.Fatalf("got %+v", got)
		}
	}
	a.Close()
	b.Close()
	if h.Active() {
		t.Fatal("still active")
	}
	select {
	case <-a.Done:
	default:
		t.Fatal("Done not closed")
	}
}

func TestListenCap(t *testing.T) {
	var h ListenHub
	var ls []*Listener
	for i := 0; i < MaxListeners; i++ {
		l, ok := h.Add()
		if !ok {
			t.Fatalf("listener %d refused", i)
		}
		ls = append(ls, l)
	}
	if _, ok := h.Add(); ok {
		t.Fatal("listener beyond the cap accepted")
	}
	ls[0].Close()
	if _, ok := h.Add(); !ok {
		t.Fatal("a freed place was not reusable")
	}
}

func TestListenSlowSubscriberDropped(t *testing.T) {
	var h ListenHub
	slow, _ := h.Add()
	fast, _ := h.Add()
	var f audio.Frame
	for i := 0; i < listenQueue+listenStall+5; i++ {
		h.Publish(0, &f) // never blocks
		select {
		case <-fast.C:
		default:
			t.Fatal("fast listener missed a frame")
		}
	}
	select {
	case <-slow.Done:
	default:
		t.Fatal("slow listener was not dropped")
	}
	if len(slow.C) != listenQueue {
		t.Fatalf("queue %d", len(slow.C))
	}
	select {
	case <-fast.Done:
		t.Fatal("fast listener dropped")
	default:
	}
}
