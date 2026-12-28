package api

import (
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/placename"
	"github.com/w1jar/nodespot/internal/radioid"
)

// The talker of the node status (GET /api/node, the SSE event "node") and
// the rows of the last-heard list (GET /api/heard) carry only what the
// network sent: a BrandMeister call often has a DMR ID and nothing else.
// The API fills in the callsign, name, place and country from the same lists as "Now
// calling" (nowcalling.go, ncResolve): the radioid.net list by DMR ID (on
// NXDN its NXDN list by NXDN ID, see byID), then by callsign, then the cache
// of hamdb.org. Every lookup is local and never
// waits: the radioid.net index keeps a small cache of the IDs it read, and
// a callsign hamdb.org has not answered yet is only queued. Only empty
// fields are filled. AllStar (a node's callsign is not a person; a bare node
// number is resolved through the node list instead), the echo test (the
// station itself) and an EchoLink link, repeater or conference (not the
// person speaking through it) are left as they are.

// person is who a DMR ID or callsign belongs to.
type person struct {
	Callsign, Name, Place string
	// Country is the country name, CC its ISO code (the web's flag).
	Country, CC string
}

// placeText is "City, Region, Country" with the empty parts left out. The
// region is the full state name for a US caller ("MA" becomes
// "Massachusetts") and the state as given elsewhere; the country is always included (the web's dashboard tile drops
// it, the flag stands for it).
func placeText(city, state, country string) string {
	region := strings.TrimSpace(state)
	if strings.EqualFold(placename.Country(strings.TrimSpace(country)), "United States") {
		region = placename.StateName(state)
	}
	var p []string
	for _, x := range []string{city, region, country} {
		if x = strings.TrimSpace(x); x != "" {
			p = append(p, x)
		}
	}
	return strings.Join(p, ", ")
}

// lookupPerson finds the person behind id or call ("" and 0 skip a key).
func (s *Server) lookupPerson(m string, id uint32, call string) (person, bool) {
	call = baseCall(call)
	if s.d.RadioID != nil {
		if id != 0 {
			if u, ok := s.byID(m, id, call); ok {
				return person{u.Callsign, u.Name(), placeText(u.City, u.State, u.Country), u.Country, placename.Code(u.Country, u.State)}, true
			}
		}
		if call != "" {
			if u, ok := s.d.RadioID.ByCallsign(call); ok {
				return person{u.Callsign, u.Name(), placeText(u.City, u.State, u.Country), u.Country, placename.Code(u.Country, u.State)}, true
			}
		}
	}
	if s.d.HamDB != nil && call != "" {
		if in, ok := s.d.HamDB.Lookup(call); ok {
			return person{call, in.Name, placeText(in.City, in.State, in.Country), in.Country, placename.Code(in.Country, in.State)}, true
		}
	}
	return person{}, false
}

// byID looks the ID of a call on mode m up: a DMR ID in the DMR list, an
// NXDN ID in the NXDN list. An NXDN call with a callsign is not looked up by
// ID: one from another mode (a DMR radio on the NXDN mode) carries the
// node's own DMR ID, which names no one in the NXDN list.
func (s *Server) byID(m string, id uint32, call string) (radioid.User, bool) {
	if m != mode.NXDN {
		return s.d.RadioID.ByID(id)
	}
	if call != "" {
		return radioid.User{}, false
	}
	return s.d.RadioID.ByNXDNID(id)
}

// enrichable reports whether a call on mode m from call is looked up (see
// mode.NamesPerson: not AllStar, the echo test, or an EchoLink link, repeater
// or conference).
func enrichable(m, call string) bool { return m != "" && mode.NamesPerson(m, call) }

// allstarNode resolves an AllStar call that carries only a node number (all
// digits) through the node list, the same way "Now calling" does (ncResolve):
// the node's callsign and its description, which the web shows as the second
// line. A call that is not a bare number, or not in the list, is left alone.
func (s *Server) allstarNode(call string) (callsign, desc string, ok bool) {
	if call == "" || s.d.Nodelist == nil {
		return "", "", false
	}
	for _, r := range call {
		if r < '0' || r > '9' {
			return "", "", false
		}
	}
	in, found := s.d.Nodelist.Lookup(call)
	if !found {
		return "", "", false
	}
	return firstWord(in.Callsign), in.Description, true
}

// fill sets the empty ones of callsign, name, place, country and cc from p.
func (p person) fill(callsign, name, place, country, cc *string) {
	if *callsign == "" {
		*callsign = p.Callsign
	}
	if *name == "" {
		*name = p.Name
	}
	if *place == "" {
		*place = p.Place
	}
	if *country == "" {
		*country = p.Country
	}
	if *cc == "" {
		*cc = p.CC
	}
}

// enrichTalker returns t with its empty fields filled (t itself when there
// is nothing to look up or nothing found; t is never modified).
func (s *Server) enrichTalker(m string, t *mode.Talker) *mode.Talker {
	if m == mode.AllStar && t != nil {
		if cs, name, ok := s.allstarNode(t.Callsign); ok {
			c := *t
			c.Callsign, c.Name, c.Place = cs, name, ""
			return &c
		}
		return t
	}
	if t == nil || !enrichable(m, t.Callsign) || (t.Callsign != "" && t.Name != "" && t.Place != "" && t.CC != "") || (t.ID == 0 && t.Callsign == "") {
		return t
	}
	p, ok := s.lookupPerson(m, t.ID, t.Callsign)
	if !ok {
		return t
	}
	c := *t
	p.fill(&c.Callsign, &c.Name, &c.Place, &c.Country, &c.CC)
	return &c
}

// enrichStatus returns st with the talker of its mode filled in. The mode
// status is copied, never changed in place: st shares it with the cache.
func (s *Server) enrichStatus(st *mode.Status) *mode.Status {
	if st == nil || (st.Talker == nil && len(st.Talkers) == 0 && len(st.Slots) == 0) {
		return st
	}
	c := *st
	changed := false
	if st.Talker != nil {
		if t := s.enrichTalker(st.Mode, st.Talker); t != st.Talker {
			c.Talker, changed = t, true
		}
	}
	// The per-slot talkers of a mode on both slots: copies, so the node
	// watch's own status is never written to.
	if len(st.Talkers) > 0 {
		l := make([]mode.Talker, len(st.Talkers))
		for i := range st.Talkers {
			l[i] = st.Talkers[i]
			if t := s.enrichTalker(st.Mode, &st.Talkers[i]); t != &st.Talkers[i] {
				l[i], changed = *t, true
			}
		}
		c.Talkers = l
	}
	if len(st.Slots) > 0 {
		l := make([]mode.SlotStatus, len(st.Slots))
		for i, ss := range st.Slots {
			l[i] = ss
			if ss.Talker != nil {
				if t := s.enrichTalker(st.Mode, ss.Talker); t != ss.Talker {
					l[i].Talker, changed = t, true
				}
			}
		}
		c.Slots = l
	}
	if !changed {
		return st
	}
	return &c
}

// enrichHeard fills the empty callsign, name and place of the rows of the
// last-heard list (l is changed in place; it is the API's own copy).
func (s *Server) enrichHeard(l []mode.Heard) {
	for i := range l {
		h := &l[i]
		if h.Mode == mode.AllStar {
			if cs, name, ok := s.allstarNode(h.Callsign); ok {
				h.Callsign, h.Name, h.Place = cs, name, ""
			}
			continue
		}
		if !enrichable(h.Mode, h.Callsign) || (h.Callsign != "" && h.Name != "" && h.Place != "" && h.CC != "") || (h.ID == 0 && h.Callsign == "") {
			continue
		}
		if p, ok := s.lookupPerson(h.Mode, h.ID, h.Callsign); ok {
			p.fill(&h.Callsign, &h.Name, &h.Place, &h.Country, &h.CC)
		}
	}
}

// nodeJSON is the cached node status as the API serves and streams it, the
// talker filled in.
func (s *Server) nodeJSON() NodeJSON {
	out := s.nw.json()
	out.AmbeOnly = s.ambeOnly()
	out.Status.Mode = s.enrichStatus(out.Status.Mode)
	if len(out.Status.Slots) > 0 {
		// Split: each slot's mode too. The slice is copied; the cache's own
		// is never written to.
		l := make([]node.SlotStatus, len(out.Status.Slots))
		copy(l, out.Status.Slots)
		for i := range l {
			l[i].Mode = s.enrichStatus(l[i].Mode)
		}
		out.Status.Slots = l
	}
	return out
}
