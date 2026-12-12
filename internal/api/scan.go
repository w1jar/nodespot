package api

import (
	"context"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
)

// pushScan sends the AllStar favorites to the node for its scan links:
// all of them (scanned while AllStar is the active mode) and the pinned
// ones (scanned while it runs in the background). Called when the node
// stream comes up and on every change of the favorites; the node keeps
// the lists in memory only.
func (s *Server) pushScan(ctx context.Context) {
	if s.d.Node == nil || s.d.Store == nil {
		return
	}
	// One push at a time, each reading the store afresh, so the last one
	// sent is the current list.
	scanPushMu.Lock()
	defer scanPushMu.Unlock()
	list, err := s.d.Store.ListFavorites(modeAllStar)
	if err != nil {
		s.d.Logger.Printf("scan lists: %v", err)
		return
	}
	l := node.ScanLists{All: []string{}, Pinned: []string{}}
	for _, f := range list {
		l.All = append(l.All, f.Target)
		if f.Pinned {
			l.Pinned = append(l.Pinned, f.Target)
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.d.Node.SetScan(cctx, l); err != nil {
		s.d.Logger.Printf("scan lists: %v", err)
	}
}

var scanPushMu sync.Mutex
