package ambe3000

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// logLine is one line a client logged.
type logLine struct {
	debug bool
	msg   string
	args  map[string]any
}

// logs records what a client logs, at Info (Log) and Debug.
type logs struct {
	mu    sync.Mutex
	lines []logLine
}

func (l *logs) attach(c *Client) {
	add := func(debug bool) func(string, ...any) {
		return func(msg string, args ...any) {
			m := map[string]any{}
			for i := 0; i+1 < len(args); i += 2 {
				m[args[i].(string)] = args[i+1]
			}
			l.mu.Lock()
			l.lines = append(l.lines, logLine{debug, msg, m})
			l.mu.Unlock()
		}
	}
	c.Log, c.Debug = add(false), add(true)
}

// find is the lines of msg at Info (debug false) or Debug.
func (l *logs) find(debug bool, msg string) []logLine {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []logLine
	for _, x := range l.lines {
		if x.debug == debug && x.msg == msg {
			out = append(out, x)
		}
	}
	return out
}

// await waits for n Info lines of msg.
func (l *logs) await(t *testing.T, msg string, n int) []logLine {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := l.find(false, msg)
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d lines of %q, want %d", len(got), msg, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The startup line says how the chip is reached and how long its reset
// took; one line sums a call up once the chip is idle, and the chip taking
// the D-Star rate is logged once per link.
func TestLogStartupAndCallSummary(t *testing.T) {
	chip, addr := startUDP(t)
	chip.Line.Store(int64(time.Millisecond)) // an answer over loopback can take 0.0 ms
	c := New(Config{Server: addr})
	var l logs
	l.attach(c)
	c.use.idle = 150 * time.Millisecond
	defer c.Close()
	checkFrames(t, c, 1) // an encode and a decode
	ready := l.await(t, "AMBE vocoder ready", 1)[0]
	if ready.args["transport"] != "UDP "+addr {
		t.Fatalf("transport %v", ready.args["transport"])
	}
	if _, ok := ready.args["reset_ms"].(float64); !ok {
		t.Fatalf("reset_ms %v", ready.args["reset_ms"])
	}
	ctx := context.Background()
	for i := range 3 {
		if _, err := c.DecodeDStar(ctx, dstarFrameOf(i)); err != nil {
			t.Fatal(err)
		}
	}
	checkFrames(t, c, 2)
	if _, err := c.DecodeDStar(ctx, dstarFrameOf(4)); err != nil {
		t.Fatal(err)
	}
	if n := len(l.find(false, "AMBE vocoder call summary")); n != 0 {
		t.Fatalf("%d summaries during the call", n)
	}
	sum := l.await(t, "AMBE vocoder call summary", 1)[0].args
	// DMR, D-Star ×3, DMR, D-Star: the link opened at the DMR rate.
	if sum["encodes"] != 2 || sum["decodes"] != 6 || sum["timeouts"] != 0 || sum["damaged"] != 0 ||
		sum["late"] != 0 || sum["rate_switches"] != 3 || sum["at"] != addr {
		t.Fatalf("summary %v", sum)
	}
	if v, ok := sum["answer_max_ms"].(float64); !ok || v <= 0 {
		t.Fatalf("answer_max_ms %v", sum["answer_max_ms"])
	}
	if n := len(l.find(false, "AMBE vocoder takes the D-Star rate")); n != 1 {
		t.Fatalf("%d lines of the D-Star rate taken, want 1 per link", n)
	}
	if n := len(l.find(true, "AMBE vocoder rate change")); n != 3 {
		t.Fatalf("%d debug lines of rate changes, want 3", n)
	}
	// Idle: no summary of nothing.
	time.Sleep(400 * time.Millisecond)
	if n := len(l.find(false, "AMBE vocoder call summary")); n != 1 {
		t.Fatalf("%d summaries, want 1", n)
	}
}

// Problems are logged as they happen, at most one Info line of a kind per
// problemEvery with the count since the last; every one at Debug.
func TestLogProblemsThrottled(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	var l logs
	l.attach(c)
	c.use.every = time.Hour
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()

	chip.BadParityNext.Store(3)
	for i := range 3 {
		if _, err := c.Decode(ctx, frameOf(i)); err == nil {
			t.Fatalf("damaged answer %d taken", i)
		}
	}
	info := l.find(false, probDamaged)
	if len(info) != 1 || info[0].args["count"] != 1 || info[0].args["kind"] != "decode" {
		t.Fatalf("damaged, Info: %v", info)
	}
	if h, _ := info[0].args["head"].(string); !strings.HasPrefix(h, "61") {
		t.Fatalf("head %q, want the packet's start byte first", h)
	}
	if n := len(l.find(true, probDamaged)); n != 3 {
		t.Fatalf("damaged, Debug: %d lines, want 3", n)
	}
	// The next line after the gap counts the ones held back.
	c.use.mu.Lock()
	c.use.every = time.Nanosecond
	c.use.mu.Unlock()
	chip.BadParityNext.Store(1)
	if _, err := c.Decode(ctx, frameOf(5)); err == nil {
		t.Fatal("damaged answer taken")
	}
	info = l.find(false, probDamaged)
	if len(info) != 2 || info[1].args["count"] != 3 {
		t.Fatalf("damaged after the gap: %v", info)
	}

	// A timeout, then its answer late: both logged.
	checkFrames(t, c, 2)
	chip.DelayNext.Store(int64(2 * DefaultTimeout))
	var pcm [vocoder.PCMSamples]int16
	if _, _, err := c.EncodeChecked(ctx, &pcm); err == nil {
		t.Fatal("a late answer was in time")
	}
	if to := l.find(false, probTimeout); len(to) != 1 || to[0].args["kind"] != "encode" {
		t.Fatalf("timeout: %v", to)
	}
	late := l.await(t, probLate, 1)[0].args
	if late["why"] != "the answer of a request that gave up" {
		t.Fatalf("late: %v", late)
	}
}
