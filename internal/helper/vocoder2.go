package helper

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// Split mode runs a second copy of the software vocoder, one per timeslot
// (docs/PLAN-slot-split.md 2.4). The copy is our own unit running the
// package's files on another local port. Nothing here is user facing: the
// ops return a result and the node only reads the runtime file.
//
//	vocoder2-start  pick a free port, (re)write the unit, start it, wait for
//	                an answer, then publish the address in the runtime file
//	vocoder2-stop   stop the unit and remove the runtime file (idempotent)

// Operation names.
const (
	OpVocoder2Start = "vocoder2-start"
	OpVocoder2Stop  = "vocoder2-stop"
)

const (
	// DefaultVocoder2Unit is the unit file of the second copy. It is not
	// enabled at boot; the panel starts it when split mode is on.
	DefaultVocoder2Unit = "/etc/systemd/system/nodespot-vocoder2.service"
	// DefaultVocoder2File holds "127.0.0.1:<port>\n" while the copy runs.
	DefaultVocoder2File = "/run/nodespot/vocoder2"

	vocoder2UnitName = "nodespot-vocoder2.service"
	vocoder2Dir      = "/opt/md380-emu"
	vocoder2Wait     = 5 * time.Second
	vocoder2Poll     = 200 * time.Millisecond

	// The package's own copy listens on 2470; ours tries 2471..2479.
	vocoder2PortFirst = 2471
	vocoder2PortLast  = 2479
	vocoder2PortMain  = 2470
)

// Vocoder2Result is the reply of vocoder2-start and vocoder2-stop. When OK is
// false, Reason says why (for example "no free port"); the caller falls back
// to one shared copy.
type Vocoder2Result struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
	Addr   string `json:"addr,omitempty"` // "127.0.0.1:<port>" when OK on start
}

// vocoder2UnitText is the unit of the second copy on the given port. The
// restriction lines are the ones of the package's drop-in.
func vocoder2UnitText(port int) string {
	return "[Unit]\nDescription=nodespot second vocoder copy\n\n" +
		"[Service]\nExecStart=" + vocoder2Dir + "/qemu-arm-static " + vocoder2Dir + "/md380-emu -S " + strconv.Itoa(port) + "\n" +
		"Restart=on-failure\n" +
		strings.TrimPrefix(vocoderDropinText, "[Service]\n")
}

// vocoder2Ports returns the candidate ports in order, never 2470.
func (o *Ops) vocoder2Ports() []int {
	if o.Vocoder2Ports != nil {
		return o.Vocoder2Ports
	}
	var p []int
	for i := vocoder2PortFirst; i <= vocoder2PortLast; i++ {
		if i != vocoder2PortMain {
			p = append(p, i)
		}
	}
	return p
}

// pickVocoder2Port returns the first candidate that binds on 127.0.0.1 UDP
// (the vocoder client speaks UDP), or 0.
func pickVocoder2Port(ports []int) int {
	for _, p := range ports {
		if p == vocoder2PortMain {
			continue
		}
		c, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err != nil {
			continue
		}
		c.Close()
		return p
	}
	return 0
}

// vocoder2Probe reports whether a vocoder answers at addr: a decode of the
// silence frame that comes back with a reply (the client counts a timeout
// as no frame).
func vocoder2Probe(ctx context.Context, addr string) bool {
	c := vocoder.NewMD380(addr, 400*time.Millisecond)
	defer c.Close()
	if _, err := c.Decode(ctx, vocoder.SilenceAMBE); err != nil {
		return false
	}
	return c.Stats().Frames > 0
}

func (o *Ops) vocoder2Unit() string { return orDefault(o.Vocoder2Unit, DefaultVocoder2Unit) }
func (o *Ops) vocoder2File() string { return orDefault(o.Vocoder2File, DefaultVocoder2File) }

func init() {
	registerSysOp(OpVocoder2Start, func(o *Ops, ctx context.Context, _ *SysRequest) (any, error) {
		return o.Vocoder2Start(ctx), nil
	})
	registerSysOp(OpVocoder2Stop, func(o *Ops, ctx context.Context, _ *SysRequest) (any, error) {
		return o.Vocoder2Stop(ctx), nil
	})
}

var vocoder2Mu sync.Mutex

// Vocoder2Start starts the second copy on a free port and publishes its
// address. Errors are reported in the result, never as an error, so the
// caller can fall back to the shared copy.
func (o *Ops) Vocoder2Start(ctx context.Context) Vocoder2Result {
	vocoder2Mu.Lock()
	defer vocoder2Mu.Unlock()
	out, _, err := o.Run.Run(ctx, "dpkg-query", "-W", "-f=${db:Status-Status}", vocoderPkg)
	if err != nil || strings.TrimSpace(out) != "installed" {
		return Vocoder2Result{Reason: "the vocoder package is not installed"}
	}
	o.vocoder2Down(ctx) // a running copy would hold its port
	port := pickVocoder2Port(o.vocoder2Ports())
	if port == 0 {
		return Vocoder2Result{Reason: "no free port"}
	}
	fail := func(format string, a ...any) Vocoder2Result {
		o.vocoder2Down(ctx)
		return Vocoder2Result{Reason: fmt.Sprintf(format, a...)}
	}
	if err := os.MkdirAll(filepath.Dir(o.vocoder2Unit()), 0o755); err != nil {
		return fail("cannot create %s: %v", filepath.Dir(o.vocoder2Unit()), err)
	}
	if err := writeAtomic(o.vocoder2Unit(), []byte(vocoder2UnitText(port))); err != nil {
		return fail("cannot write the unit: %v", err)
	}
	if out, code, err := o.Run.Run(ctx, "systemctl", "daemon-reload"); err != nil || code != 0 {
		return fail("systemctl daemon-reload failed: %s", runFailure(out, err))
	}
	if out, code, err := o.Run.Run(ctx, "systemctl", "start", vocoder2UnitName); err != nil || code != 0 {
		return fail("the second copy did not start: %s", runFailure(out, err))
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if !o.vocoder2WaitReady(ctx, addr) {
		return fail("the second copy did not answer on port %d", port)
	}
	if err := os.MkdirAll(filepath.Dir(o.vocoder2File()), 0o755); err != nil {
		return fail("cannot create %s: %v", filepath.Dir(o.vocoder2File()), err)
	}
	if err := writeAtomic(o.vocoder2File(), []byte(addr+"\n")); err != nil {
		return fail("cannot write the runtime file: %v", err)
	}
	return Vocoder2Result{OK: true, Addr: addr}
}

// Vocoder2Stop stops the second copy and removes the runtime file.
func (o *Ops) Vocoder2Stop(ctx context.Context) Vocoder2Result {
	vocoder2Mu.Lock()
	defer vocoder2Mu.Unlock()
	o.vocoder2Down(ctx)
	return Vocoder2Result{OK: true}
}

// vocoder2Down removes the runtime file first (so the node stops using the
// address), then stops the unit. A unit that is not loaded is fine.
func (o *Ops) vocoder2Down(ctx context.Context) {
	os.Remove(o.vocoder2File())
	o.Run.Run(ctx, "systemctl", "stop", vocoder2UnitName)
}

func (o *Ops) vocoder2WaitReady(ctx context.Context, addr string) bool {
	probe := o.Vocoder2Probe
	if probe == nil {
		probe = vocoder2Probe
	}
	wait := o.Vocoder2Timeout
	if wait <= 0 {
		wait = vocoder2Wait
	}
	deadline := time.Now().Add(wait)
	for {
		if probe(ctx, addr) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(vocoder2Poll):
		}
	}
}

func runFailure(out string, err error) string {
	if err != nil {
		return err.Error()
	}
	return LastLines(out, 3)
}

// Vocoder2Start calls vocoder2-start.
func (c *Client) Vocoder2Start(ctx context.Context) (Vocoder2Result, error) {
	var v Vocoder2Result
	return v, c.sys(ctx, OpVocoder2Start, nil, &v, 1<<16)
}

// Vocoder2Stop calls vocoder2-stop.
func (c *Client) Vocoder2Stop(ctx context.Context) (Vocoder2Result, error) {
	var v Vocoder2Result
	return v, c.sys(ctx, OpVocoder2Stop, nil, &v, 1<<16)
}

// Vocoder2Start simulates a second copy (nothing happens).
func (d *DemoSystem) Vocoder2Start(context.Context) (Vocoder2Result, error) {
	return Vocoder2Result{OK: true, Addr: "127.0.0.1:2471"}, nil
}

// Vocoder2Stop simulates the stop (nothing happens).
func (d *DemoSystem) Vocoder2Stop(context.Context) (Vocoder2Result, error) {
	return Vocoder2Result{OK: true}, nil
}
