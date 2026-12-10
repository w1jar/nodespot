package node

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// A debug aid (nodespot-node -debug): the frames the node gives to the
// listeners are also written to a WAV file per slot tag, to tell a node-side
// decode or pacing problem from a browser-side one. The file
// <dir>/listen-slot<tag>.wav holds exactly the PCM given to ListenHub.Publish
// for that tag (8 kHz mono s16), from the first frame of a call to its end, and
// is overwritten by the next call. A call is what the tag publishes without a
// pause of listenCapGap; a call is cut off at listenCapMax. The publish path
// only does a non-blocking send into a buffered channel; a goroutine writes
// the files, and a frame that does not fit the channel is dropped and counted.
const (
	// ListenCaptureDir is where the debug captures go.
	ListenCaptureDir = "/run/nodespot-node"
	listenCapGap     = 3 * time.Second
	listenCapMax     = 120 * time.Second // of audio per call
	listenCapQueue   = 512
)

type capFrame struct {
	tag int
	pcm audio.Frame
}

type capFile struct {
	f      *os.File
	path   string
	frames int
	last   time.Time
	full   bool // the cap was reached: nothing more until the next call
}

type listenCapture struct {
	dir   string
	log   *slog.Logger
	ch    chan capFrame
	lost  atomic.Int64
	files map[int]*capFile
	now   func() time.Time
}

func newListenCapture(dir string, log *slog.Logger) *listenCapture {
	return &listenCapture{dir: dir, log: log, ch: make(chan capFrame, listenCapQueue), files: map[int]*capFile{}, now: time.Now}
}

// offer is the hub's tap: it never blocks.
func (c *listenCapture) offer(tag int, f *audio.Frame) {
	select {
	case c.ch <- capFrame{tag: tag, pcm: *f}:
	default:
		c.lost.Add(1)
	}
}

func (c *listenCapture) run(ctx context.Context) {
	t := time.NewTicker(listenCapGap / 4)
	defer t.Stop()
	defer func() {
		for { // what the publisher already queued
			select {
			case fr := <-c.ch:
				c.write(fr, c.now())
				continue
			default:
			}
			break
		}
		for tag := range c.files {
			c.closeFile(tag)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case fr := <-c.ch:
			c.write(fr, c.now())
		case now := <-t.C:
			for tag, cf := range c.files {
				if now.Sub(cf.last) >= listenCapGap {
					c.closeFile(tag)
				}
			}
		}
	}
}

func (c *listenCapture) write(fr capFrame, now time.Time) {
	cf := c.files[fr.tag]
	if cf != nil && now.Sub(cf.last) >= listenCapGap {
		c.closeFile(fr.tag)
		cf = nil
	}
	if cf == nil {
		path := filepath.Join(c.dir, fmt.Sprintf("listen-slot%d.wav", fr.tag))
		if err := os.MkdirAll(c.dir, 0o755); err != nil {
			c.fail(err)
			return
		}
		f, err := os.Create(path)
		if err != nil {
			c.fail(err)
			return
		}
		cf = &capFile{f: f, path: path}
		c.files[fr.tag] = cf
		if _, err := f.Write(wavHeader(0)); err != nil {
			c.fail(err)
			c.closeFile(fr.tag)
			return
		}
	}
	cf.last = now
	if cf.full {
		return
	}
	if time.Duration(cf.frames+1)*audio.FrameDuration > listenCapMax {
		cf.full = true
		return
	}
	var b [audio.FrameSamples * 2]byte
	for i, v := range fr.pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	if _, err := cf.f.Write(b[:]); err != nil {
		c.fail(err)
		cf.full = true
		return
	}
	cf.frames++
}

func (c *listenCapture) fail(err error) {
	if c.log != nil {
		c.log.Debug("listen: capture failed", "dir", c.dir, "err", err)
	}
}

// closeFile writes the header's sizes and closes the file of tag.
func (c *listenCapture) closeFile(tag int) {
	cf := c.files[tag]
	if cf == nil {
		return
	}
	delete(c.files, tag)
	if _, err := cf.f.WriteAt(wavHeader(cf.frames*audio.FrameSamples*2), 0); err != nil {
		c.fail(err)
	}
	cf.f.Close()
	if c.log != nil {
		c.log.Debug("listen: capture closed", "path", cf.path, "frames", cf.frames, "lost", c.lost.Load())
	}
}

// wavHeader is the 44-byte header of 8 kHz mono s16 PCM of n data bytes.
func wavHeader(n int) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+n))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 1) // mono
	binary.LittleEndian.PutUint32(h[24:], 8000)
	binary.LittleEndian.PutUint32(h[28:], 16000)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(n))
	return h
}

// startListenCapture starts the debug capture when the node runs with debug
// on. Called from Start.
func (e *Engine) startListenCapture() {
	if !e.o.Debug {
		return
	}
	dir := e.o.ListenCaptureDir
	if dir == "" {
		dir = ListenCaptureDir
	}
	c := newListenCapture(dir, e.log)
	tap := c.offer
	e.listen.tap.Store(&tap)
	e.wg.Add(1)
	go func() { defer e.wg.Done(); c.run(e.ctx) }()
}
