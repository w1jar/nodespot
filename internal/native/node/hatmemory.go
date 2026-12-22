package node

import (
	"container/list"
	"strconv"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Constants of the per-station level memory of the hat leveler.
const (
	// HatMemoryMax is how many stations the memory keeps; the least recently
	// used one goes first.
	HatMemoryMax = 500
	// HatMemoryWeight is the weight of a new call in a station's remembered
	// level (an exponential average).
	HatMemoryWeight = 0.3
)

// The leveler's modes, as HatOther.Mode and the station keys name them. The
// DMR networks (BrandMeister, TGIF, DMR+) share one ID space.
const (
	HatModeDMR  = "dmr"
	HatModeYSF  = "ysf"
	HatModeNXDN = "nxdn"
	HatModeP25  = "p25"
)

// hatModeOf is the leveler's mode of a mode name: HatModeYSF for the YSF
// mode, HatModeNXDN for NXDN, HatModeP25 for P25 and HatModeDMR for any other (the DMR networks).
func hatModeOf(name string) string {
	switch name {
	case mode.YSF:
		return HatModeYSF
	case mode.NXDN:
		return HatModeNXDN
	case mode.P25:
		return HatModeP25
	}
	return HatModeDMR
}

// hatStationKey is the memory key of a station of the mode called name: its
// callsign on YSF (trimmed, upper case, no "/P" or "-7" part), its ID on NXDN,
// P25 and the DMR networks, each behind the mode's prefix so a DMR ID and an NXDN
// ID with the same digits are two stations. "" when the call names no
// station.
func hatStationKey(name, src string, id uint32) string {
	m := hatModeOf(name)
	if m == HatModeYSF {
		if c := rf.StationCall(src); c != "" {
			return m + ":" + c
		}
		return ""
	}
	if id == 0 {
		return ""
	}
	return m + ":" + strconv.FormatUint(uint64(id), 10)
}

// hatMemory remembers the estimated P.56 level (dBov, as the leveler
// estimates it) of the stations heard, by station key (hatStationKey): an
// exponential average over their calls. It stores the estimate, not the correction. It
// is in memory only (empty after a restart) and keeps at most HatMemoryMax
// stations, evicting the least recently used. Not safe for concurrent use:
// the hatMeter's lock guards it.
type hatMemory struct {
	max   int
	order *list.List // front is the most recently used
	byID  map[string]*list.Element
}

type hatMemEntry struct {
	key string
	est float64
}

func newHatMemory(max int) *hatMemory {
	return &hatMemory{max: max, order: list.New(), byID: map[string]*list.Element{}}
}

// get is the remembered level of key and whether there is one; it counts as
// a use.
func (h *hatMemory) get(key string) (float64, bool) {
	el, ok := h.byID[key]
	if !ok {
		return 0, false
	}
	h.order.MoveToFront(el)
	return el.Value.(*hatMemEntry).est, true
}

// update folds the estimate of one more call of key into its remembered level
// (the first call sets it).
func (h *hatMemory) update(key string, est float64) {
	if el, ok := h.byID[key]; ok {
		e := el.Value.(*hatMemEntry)
		e.est = (1-HatMemoryWeight)*e.est + HatMemoryWeight*est
		h.order.MoveToFront(el)
		return
	}
	h.byID[key] = h.order.PushFront(&hatMemEntry{key: key, est: est})
	for h.order.Len() > h.max {
		last := h.order.Back()
		h.order.Remove(last)
		delete(h.byID, last.Value.(*hatMemEntry).key)
	}
}

// len is how many stations are remembered.
func (h *hatMemory) len() int { return h.order.Len() }

// clear forgets every station.
func (h *hatMemory) clear() {
	h.order.Init()
	clear(h.byID)
}
