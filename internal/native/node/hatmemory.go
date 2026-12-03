package node

import "container/list"

// Constants of the per-station level memory of the DMR leveler.
const (
	// HatMemoryMax is how many stations the memory keeps; the least recently
	// used one goes first.
	HatMemoryMax = 500
	// HatMemoryWeight is the weight of a new call in a station's remembered
	// level (an exponential average).
	HatMemoryWeight = 0.3
)

// hatMemory remembers the estimated P.56 level (dBov, as the leveler
// estimates it) of the stations heard, by source DMR ID: an exponential
// average over their calls. It stores the estimate, not the correction. It
// is in memory only (empty after a restart) and keeps at most HatMemoryMax
// stations, evicting the least recently used. Not safe for concurrent use:
// the hatMeter's lock guards it.
type hatMemory struct {
	max   int
	order *list.List // front is the most recently used
	byID  map[uint32]*list.Element
}

type hatMemEntry struct {
	src uint32
	est float64
}

func newHatMemory(max int) *hatMemory {
	return &hatMemory{max: max, order: list.New(), byID: map[uint32]*list.Element{}}
}

// get is the remembered level of src and whether there is one; it counts as
// a use.
func (h *hatMemory) get(src uint32) (float64, bool) {
	el, ok := h.byID[src]
	if !ok {
		return 0, false
	}
	h.order.MoveToFront(el)
	return el.Value.(*hatMemEntry).est, true
}

// update folds the estimate of one more call of src into its remembered level
// (the first call sets it).
func (h *hatMemory) update(src uint32, est float64) {
	if el, ok := h.byID[src]; ok {
		e := el.Value.(*hatMemEntry)
		e.est = (1-HatMemoryWeight)*e.est + HatMemoryWeight*est
		h.order.MoveToFront(el)
		return
	}
	h.byID[src] = h.order.PushFront(&hatMemEntry{src: src, est: est})
	for h.order.Len() > h.max {
		last := h.order.Back()
		h.order.Remove(last)
		delete(h.byID, last.Value.(*hatMemEntry).src)
	}
}

// len is how many stations are remembered.
func (h *hatMemory) len() int { return h.order.Len() }

// clear forgets every station.
func (h *hatMemory) clear() {
	h.order.Init()
	clear(h.byID)
}
