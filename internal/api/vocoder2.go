package api

import (
	"context"
	"time"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/native/node"
)

// Vocoder2Host is the part of the helper that runs the second vocoder copy
// Split mode and a duplex hat use (helper/vocoder2.go). A SystemHost without it does nothing.
// Nothing here reaches the user: results go to the journal only.
type Vocoder2Host interface {
	Vocoder2Start(ctx context.Context) (helper.Vocoder2Result, error)
	Vocoder2Stop(ctx context.Context) (helper.Vocoder2Result, error)
}

// vocoder2Timeout bounds one start or stop (a start waits about 5 s for the
// copy to answer).
const vocoder2Timeout = 30 * time.Second

// wantVocoder2 reports whether the second copy should run for st: in Split,
// or on a duplex hat (two timeslots, each decoded by its own copy), with the
// software vocoder (an AMBE chip replaces it).
func wantVocoder2(st node.Status) bool {
	return (st.Split || st.Radio.Duplex) && st.Vocoder.Kind == node.VocoderSoftware
}

// trackVocoder2 follows whether the second copy is wanted (wantVocoder2) in
// every status the server takes in (a station save, a config reload or
// backup restore, the first answer of the node) and syncs it when that
// changes. The first status only starts the copy when it is wanted.
func (s *Server) trackVocoder2(st node.Status) {
	on := wantVocoder2(st)
	s.voc2.Lock()
	first, changed := !s.voc2.seen, s.voc2.on != on
	s.voc2.seen, s.voc2.on = true, on
	s.voc2.Unlock()
	if (first && on) || (!first && changed) {
		s.syncVocoder2(on)
	}
}

// syncVocoder2 starts (on) or stops (off) the second vocoder copy in the
// background, so a save does not wait for it. One worker applies the latest
// wish until it matches. The node picks up the copy's address by itself.
func (s *Server) syncVocoder2(on bool) {
	h, ok := s.d.SysHost.(Vocoder2Host)
	if !ok || h == nil {
		return
	}
	s.voc2.Lock()
	s.voc2.want = on
	if s.voc2.busy {
		s.voc2.Unlock()
		return
	}
	s.voc2.busy = true
	s.voc2.Unlock()
	go func() {
		for {
			s.voc2.Lock()
			want := s.voc2.want
			s.voc2.Unlock()
			s.runVocoder2(h, want)
			s.voc2.Lock()
			if s.voc2.want == want {
				s.voc2.busy = false
				s.voc2.Unlock()
				return
			}
			s.voc2.Unlock()
		}
	}()
}

// runVocoder2 does one start or stop and logs the result (journal only).
func (s *Server) runVocoder2(h Vocoder2Host, on bool) {
	ctx, cancel := context.WithTimeout(context.Background(), vocoder2Timeout)
	defer cancel()
	if on {
		res, err := h.Vocoder2Start(ctx)
		switch {
		case err != nil:
			s.d.Logger.Printf("vocoder: could not start the second copy: %v; TS1 shares the main vocoder", err)
		case !res.OK:
			s.d.Logger.Printf("vocoder: second copy not started (%s); TS1 shares the main vocoder", res.Reason)
		default:
			s.d.Logger.Printf("vocoder: second copy running at %s", res.Addr)
		}
		return
	}
	if res, err := h.Vocoder2Stop(ctx); err != nil {
		s.d.Logger.Printf("vocoder: could not stop the second copy: %v", err)
	} else if !res.OK {
		s.d.Logger.Printf("vocoder: second copy not stopped (%s)", res.Reason)
	}
}
