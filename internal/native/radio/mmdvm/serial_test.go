package mmdvm_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

func TestSerialPassthrough(t *testing.T) {
	h := start(t, fake.Options{Protocol: 2, Description: fixtureDesc}, nil)
	if err := h.d.SerialWrite([]byte("x")); !errors.Is(err, mmdvm.ErrSerialNotReady) && !h.d.SerialReady() {
		t.Fatalf("write before open: %v", err)
	}
	h.waitOpen()
	// 100 bytes leave as frames of at most 48 bytes, in order.
	want := bytes.Repeat([]byte("abcdefghij"), 10)
	if err := h.d.SerialWrite(want); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool {
		var got []byte
		for _, f := range h.m.Commands() {
			if f.Cmd == mmdvm.CmdSerialData {
				if len(f.Payload) > 48 {
					t.Errorf("frame of %d bytes", len(f.Payload))
				}
				got = append(got, f.Payload...)
			}
		}
		return bytes.Equal(got, want)
	})
	// Bytes from the screen come back.
	if err := h.m.Inject([]byte{mmdvm.FrameStart, 6, mmdvm.CmdSerialData, 0x65, 0x01, 0x02}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var got []byte
	buf := make([]byte, 16)
	for time.Now().Before(deadline) && len(got) < 3 {
		got = append(got, buf[:h.d.SerialRead(buf)]...)
		time.Sleep(time.Millisecond)
	}
	if !bytes.Equal(got, []byte{0x65, 0x01, 0x02}) {
		t.Fatalf("read %x", got)
	}
}

func TestSerialQueueFull(t *testing.T) {
	h := start(t, fake.Options{Protocol: 2, Description: fixtureDesc}, nil)
	h.waitOpen()
	big := make([]byte, 5000)
	if err := h.d.SerialWrite(big); !errors.Is(err, mmdvm.ErrSerialFull) {
		t.Fatalf("got %v, want ErrSerialFull", err)
	}
	if err := h.d.SerialWrite([]byte("ok")); err != nil {
		t.Fatalf("a small write after a refused one: %v", err)
	}
}
