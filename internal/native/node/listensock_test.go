package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The audio socket carries a browser's push-to-talk both ways, and the
// connection closing ends its transmission.
func TestAudioSocketPTT(t *testing.T) {
	g, bm := webRig(t)
	dir, err := os.MkdirTemp("", "nsptt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	control := filepath.Join(dir, "control.sock")
	ln, err := Listen(AudioSocketFor(control))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = NewServer(g.e, ServerOptions{}).ServeAudio(ctx, ln) }()
	a, err := NewClient(control).OpenAudio(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	if err := a.Send(AudioKey, 0, nil); err != nil {
		t.Fatal(err)
	}
	typ, _, p, err := a.Next()
	if err != nil || typ != AudioState {
		t.Fatalf("answer %d %v", typ, err)
	}
	var st WebState
	if err := json.Unmarshal(p, &st); err != nil || st.PTT != WebTX || st.Talker != "N0CALL" {
		t.Fatalf("state %s %v", p, err)
	}
	f := frame(1234)
	pcm := AppendAudioFrame(nil, 0, &f)[AudioHeaderLen:]
	for i := 0; i < 5; i++ {
		if err := a.Send(AudioTX, 0, pcm); err != nil {
			t.Fatal(err)
		}
	}
	_ = a.Send(AudioTX, 0, pcm[:10]) // not a frame: dropped
	waitFor(t, func() bool {
		g.e.mu.Lock()
		defer g.e.mu.Unlock()
		return len(g.e.web.q) == 5
	})
	g.step(5)
	if countLoud(bm.Sent()) == 0 {
		t.Fatal("the browser's audio did not reach the mode")
	}
	a.Close()
	waitFor(t, func() bool {
		g.e.mu.Lock()
		defer g.e.mu.Unlock()
		return g.e.web.owner == nil
	})
	if _, _, _, ends := bm.Counts(); ends != 1 {
		t.Fatalf("EndTx %d times", ends)
	}
}
