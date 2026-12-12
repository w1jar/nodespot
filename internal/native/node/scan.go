package node

import (
	"context"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// ScanLists are the AllStar favorites to keep scan links to (OpScan): All
// while AllStar is the active mode, Pinned while it runs in the background
// (allstar/scan.go). The web app sends them at start and on every change of
// the favorites; the node keeps them in memory only. Retry lists nodes whose
// favorite was just added or edited: a node among them that ended a scan
// link is scanned again.
type ScanLists struct {
	All    []string `json:"all"`
	Pinned []string `json:"pinned"`
	Retry  []string `json:"retry,omitempty"`
}

// SetScan records the favorites to scan and hands them to the AllStar
// mode, if it is built. A mode built later gets them in build.
func (e *Engine) SetScan(l ScanLists) {
	e.mu.Lock()
	e.scan = ScanLists{All: append([]string(nil), l.All...), Pinned: append([]string(nil), l.Pinned...)}
	in := e.modes[mode.AllStar]
	e.mu.Unlock()
	if in == nil {
		return
	}
	if sc, ok := in.m.(mode.Scanner); ok {
		sc.SetScan(l.All, l.Pinned)
		if len(l.Retry) > 0 {
			sc.RetryScan(l.Retry)
		}
	}
}

// SetScan sends the favorites to scan to the node.
func (c *Client) SetScan(ctx context.Context, l ScanLists) error {
	return c.Call(ctx, OpScan, l, nil)
}
