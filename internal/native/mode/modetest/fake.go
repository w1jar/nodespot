// Package modetest has a fake Mode for testing the node.
package modetest

import (
	"context"
	"sync"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Fake is a Mode that records what the node does to it and lets a test
// play network audio. It is safe for concurrent use.
type Fake struct {
	mode.Base

	mu        sync.Mutex
	started   int
	stopped   int
	running   bool
	target    *mode.Target
	sent      []audio.Frame
	txEnds    int
	connects  []mode.Target
	discs     int
	keyed     bool
	ConnectFn func(mode.Target) error // optional: Connect's result
	dir       []mode.DirEntry         // the station directory (SetDirectory)
	dirLoaded bool
	onRetune  func(*mode.Target)
	refused   error // TxRefused, until EndTx
	noLink    bool  // SetTxLinked(false)
	heard     *mode.Target
	offers    []mode.Target
}

var (
	_ mode.Searcher = (*Fake)(nil)
	_ mode.Retuner  = (*Fake)(nil)

	_ mode.LastHearer = (*Fake)(nil)
)

// SetLastHeard sets what LastHeard reports (nil at first).
func (f *Fake) SetLastHeard(t *mode.Target) {
	f.mu.Lock()
	f.heard = t
	f.mu.Unlock()
}

// LastHeard implements mode.LastHearer.
func (f *Fake) LastHeard() *mode.Target {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heard
}

// OfferHang implements mode.LastHearer.
func (f *Fake) OfferHang(t mode.Target) {
	f.mu.Lock()
	f.offers = append(f.offers, t)
	f.mu.Unlock()
}

// Offers are the targets OfferHang was called with.
func (f *Fake) Offers() []mode.Target {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mode.Target(nil), f.offers...)
}

// OnRetune implements mode.Retuner.
func (f *Fake) OnRetune(fn func(*mode.Target)) {
	f.mu.Lock()
	f.onRetune = fn
	f.mu.Unlock()
}

// Retune plays a retune from RF: the target becomes t (nil: unlinked) and
// the node is told.
func (f *Fake) Retune(t *mode.Target) {
	f.mu.Lock()
	fn := f.onRetune
	f.target = t
	f.mu.Unlock()
	f.SetTarget(t)
	if fn != nil {
		fn(t)
	}
}

// SetDirectory gives the fake a station directory to search; nil makes it
// not loaded again.
func (f *Fake) SetDirectory(list []mode.DirEntry) {
	f.mu.Lock()
	f.dir, f.dirLoaded = list, list != nil
	f.mu.Unlock()
}

// SearchDirectory implements mode.Searcher with mode.SearchEntries.
func (f *Fake) SearchDirectory(_ context.Context, q string, limit int) (mode.DirResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirLoaded {
		return mode.DirResult{Results: []mode.DirEntry{}}, nil
	}
	return mode.DirResult{Loaded: true, Results: mode.SearchEntries(f.dir, q, limit)}, nil
}

// New returns a Fake named name.
func New(name string) *Fake {
	f := &Fake{}
	f.Init(name, name, nil)
	return f
}

// Start implements mode.Mode.
func (f *Fake) Start(context.Context) error {
	f.mu.Lock()
	f.started++
	f.running = true
	f.mu.Unlock()
	f.SetState(mode.StateReady, "", "")
	return nil
}

// Connect implements mode.Mode.
func (f *Fake) Connect(_ context.Context, t mode.Target) error {
	if f.ConnectFn != nil {
		if err := f.ConnectFn(t); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.connects = append(f.connects, t)
	c := t
	f.target = &c
	f.mu.Unlock()
	f.SetTarget(&c)
	f.SetState(mode.StateConnected, t.ID, "")
	return nil
}

// Disconnect implements mode.Mode.
func (f *Fake) Disconnect(context.Context) error {
	f.mu.Lock()
	f.discs++
	f.target = nil
	f.mu.Unlock()
	f.SetTarget(nil)
	f.SetState(mode.StateReady, "", "")
	return nil
}

// Stop implements mode.Mode.
func (f *Fake) Stop() error {
	f.mu.Lock()
	f.stopped++
	f.running = false
	f.target = nil
	f.mu.Unlock()
	f.Unkey()
	f.SetTarget(nil)
	f.SetState(mode.StateIdle, "", "")
	return nil
}

// SetTxLinked sets what TxLinked reports (true at first).
func (f *Fake) SetTxLinked(ok bool) {
	f.mu.Lock()
	f.noLink = !ok
	f.mu.Unlock()
}

// TxLinked reports whether audio sent now goes anywhere, as the real modes do.
func (f *Fake) TxLinked() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.noLink
}

// Send implements mode.Mode.
func (f *Fake) Send(fr audio.Frame) {
	f.mu.Lock()
	f.sent = append(f.sent, fr)
	f.mu.Unlock()
}

// EndTx implements mode.Mode.
func (f *Fake) EndTx() {
	f.mu.Lock()
	f.txEnds++
	f.refused = nil
	f.mu.Unlock()
}

// RefuseTx plays the mode's vocoder refusing the transmission in progress
// (dv.Mode.TxRefused): TxRefused reports err until EndTx.
func (f *Fake) RefuseTx(err error) {
	f.mu.Lock()
	f.refused = err
	f.mu.Unlock()
}

// TxRefused is dv.Mode.TxRefused: what RefuseTx set, until EndTx.
func (f *Fake) TxRefused() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refused
}

// Talking implements mode.Mode.
func (f *Fake) Talking() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.keyed
}

// Key marks the network as talking and queues frames for the radio.
func (f *Fake) Key(callsign string, frames ...audio.Frame) {
	f.mu.Lock()
	f.keyed = true
	f.mu.Unlock()
	f.TalkStart(mode.Talker{Callsign: callsign})
	for _, fr := range frames {
		f.Deliver(fr)
	}
}

// KeyTalker is Key with every detail of the talker (a DMR ID, a name).
func (f *Fake) KeyTalker(t mode.Talker) {
	f.mu.Lock()
	f.keyed = true
	f.mu.Unlock()
	f.TalkStart(t)
}

// Unkey marks the network as quiet.
func (f *Fake) Unkey() {
	f.mu.Lock()
	was := f.keyed
	f.keyed = false
	f.mu.Unlock()
	if was {
		f.TalkEnd()
	}
}

// Running reports whether Start was called more recently than Stop.
func (f *Fake) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

// Counts returns how often Start, Stop, Disconnect and EndTx were called.
func (f *Fake) Counts() (started, stopped, disconnects, txEnds int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started, f.stopped, f.discs, f.txEnds
}

// Sent returns a copy of every frame the node sent.
func (f *Fake) Sent() []audio.Frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]audio.Frame(nil), f.sent...)
}

// Connects returns every Connect target.
func (f *Fake) Connects() []mode.Target {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mode.Target(nil), f.connects...)
}

var _ mode.Mode = (*Fake)(nil)
