package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/node"
)

// ownCallBase is the callsign inside a call with a prefix or suffix ("N0CALL/P", "N0CALL-L", "VE3/N0CALL" all give
// "N0CALL"): the longest part, split at "/" and "-", that holds a letter and a digit. Upper case; "" for an empty call.
func ownCallBase(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	best := ""
	for _, p := range strings.FieldsFunc(call, func(r rune) bool { return r == '/' || r == '-' || unicode.IsSpace(r) }) {
		if len(p) > len(best) && strings.ContainsFunc(p, unicode.IsDigit) && strings.ContainsFunc(p, unicode.IsLetter) {
			best = p
		}
	}
	if best == "" { // nothing that looks like a call: compare the whole text
		return call
	}
	return best
}

// isOwnCall reports whether call is one of the station's own calls (the base calls are compared).
func isOwnCall(call string, own []string) bool {
	b := ownCallBase(call)
	return b != "" && slices.ContainsFunc(own, func(o string) bool { return ownCallBase(o) == b })
}

// ownIdentity collects what the QSO log takes as the station itself: the station callsign and the callsign of each
// mode, and the DMR and NXDN IDs of the station and of each mode (the DMR ID of a mode in the settings, as the
// BrandMeister, TGIF, DMR+ connections, Beacon, P25 and the others have it). The web adds the 2-digit ESSID extension.
func ownIdentity(st node.Station, modes []node.ModeInfo) (calls, ids []string) {
	addCall := func(c string) {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" && !slices.Contains(calls, c) {
			calls = append(calls, c)
		}
	}
	addID := func(v string) {
		if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 32); err == nil && n > 0 && !slices.Contains(ids, strconv.FormatUint(n, 10)) {
			ids = append(ids, strconv.FormatUint(n, 10))
		}
	}
	addCall(st.Callsign)
	addID(strconv.FormatUint(uint64(st.DMRID), 10))
	addID(strconv.FormatUint(uint64(st.NXDNID), 10))
	for _, m := range modes {
		addCall(m.Settings.Get(dv.KeyCallsign, ""))
		addID(m.Settings.Get(dv.KeyDMRID, ""))
		addID(m.Settings.Get(dv.KeyNXDNID, ""))
	}
	return calls, ids
}

// ownCalls are the own calls of the station: its callsign and the callsigns saved for the modes. Empty when the node
// is not reachable.
func (s *Server) ownCalls(r *http.Request) (calls, ids []string) {
	if s.d.Node == nil {
		return nil, nil
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.Station(ctx)
	if err != nil {
		return nil, nil
	}
	modes, _ := s.d.Node.Modes(ctx)
	return ownIdentity(st, modes)
}
