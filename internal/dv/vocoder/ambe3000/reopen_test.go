package ambe3000

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// testNames are the addresses of the names ("NAME.test:1") that tests look
// up, and how often each was.
var testNames = struct {
	sync.Mutex
	at map[string]string
	n  map[string]int
}{at: map[string]string{}, n: map[string]int{}}

func init() {
	real := lookUp
	lookUp = func(name string) (*net.UDPAddr, error) {
		if strings.HasSuffix(name, ".test:1") {
			testNames.Lock()
			testNames.n[name]++
			name = testNames.at[name]
			testNames.Unlock()
		}
		return real(name)
	}
}

func setName(name, addr string) {
	testNames.Lock()
	defer testNames.Unlock()
	testNames.at[name] = addr
}

func lookups(name string) int {
	testNames.Lock()
	defer testNames.Unlock()
	return testNames.n[name]
}

// TestReopensWithoutFrames: the link that stopped answering is opened again
// at once, not when the next frame comes, and its server's name is not looked
// up again.
func TestReopensWithoutFrames(t *testing.T) {
	chip, addr := startUDP(t)
	const name = "reopen.test:1"
	setName(name, addr)
	c := New(Config{Server: name, Timeout: 5 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	resets, before := chip.Resets.Load(), lookups(name)
	chip.Drop.Store(reopenAfter)
	for i := range reopenAfter {
		_, _ = c.Decode(context.Background(), frameOf(i))
	}
	for end := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		open := c.cur != nil
		c.mu.Unlock()
		if open {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not opened again without a frame")
		}
	}
	if n := chip.Resets.Load() - resets; n != 1 {
		t.Errorf("%d resets, want 1", n)
	}
	if before == 0 || lookups(name) != before {
		t.Errorf("the name was looked up %d times, then %d", before, lookups(name))
	}
	checkFrames(t, c, 2)
}

// TestServerMoves: a server that no longer answers at its address is looked
// up again.
func TestServerMoves(t *testing.T) {
	chip, addr := startUDP(t)
	const name = "moves.test:1"
	setName(name, addr)
	c := New(Config{Server: name, Timeout: 5 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	_, addr = startUDP(t)
	setName(name, addr)
	downBySilence(t, c, chip)
	for end := time.Now().Add(5 * time.Second); c.Stats().Down; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not found at its new address")
		}
	}
	checkFrames(t, c, 2)
}
