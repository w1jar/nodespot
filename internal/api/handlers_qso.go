package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/store"
)

func (s *Server) qsoRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/qso", s.authed(s.handleQSOList))
	m.HandleFunc("POST /api/qso", s.authed(s.handleQSOCreate))
	m.HandleFunc("GET /api/qso/defaults", s.authed(s.handleQSODefaults))
	m.HandleFunc("GET /api/qso/export", s.authed(s.handleQSOExport))
	m.HandleFunc("POST /api/qso/import", s.authed(s.handleQSOImport))
	m.HandleFunc("GET /api/qso/lookup", s.authed(s.handleQSOLookup))
	m.HandleFunc("GET /api/qso/{id}", s.authed(s.handleQSOGet))
	m.HandleFunc("PUT /api/qso/{id}", s.authed(s.handleQSOUpdate))
	m.HandleFunc("DELETE /api/qso/{id}", s.authed(s.handleQSODelete))
	m.HandleFunc("POST /api/qso/{id}/end", s.authed(s.handleQSOEnd))
}

// qsoGridWaits are the QSOs whose grid waits for a hamdb.org answer (id to call and since when); capped, and dropped
// after an hour, since a lookup the queue dropped never answers.
type qsoGridWaits struct {
	mu sync.Mutex
	m  map[int64]qsoGridWait
}

type qsoGridWait struct {
	call string
	at   time.Time
}

const (
	qsoGridWaitMax = 100
	qsoGridWaitTTL = time.Hour
)

// hamdbGrid returns the grid square of call from the cache of hamdb.org: the grid ("" when there is none), whether an
// answer is cached, and whether one is awaited now (the lookup is queued, for hamdbChanged to find). It never waits.
func (s *Server) hamdbGrid(call string) (grid string, cached, awaited bool) {
	call = baseCall(call)
	if s.d.HamDB == nil || !s.d.HamDB.Enabled() || !hamdb.ValidCall(call) {
		return "", false, false
	}
	if in, ok, cached := s.d.HamDB.Peek(call); cached {
		if ok {
			grid, _ = qsolog.NormalizeGrid(in.Grid)
		}
		return grid, true, false
	}
	s.d.HamDB.Lookup(call)
	return "", false, true
}

// qsoFillGrid fills q.Grid from the cache of hamdb.org when it is empty and reports whether the answer is still awaited.
// It never does for the station's own call: the grid of the other station is not ours.
func (s *Server) qsoFillGrid(r *http.Request, q *qsolog.QSO) bool {
	if q.Grid != "" || q.Call == "" {
		return false
	}
	if calls, _ := s.ownCalls(r); isOwnCall(q.Call, append(calls, q.StationCallsign)) {
		return false
	}
	g, _, awaited := s.hamdbGrid(q.Call)
	q.Grid = g
	return awaited
}

// qsoAwaitGrid remembers that the grid of a saved QSO is awaited.
func (s *Server) qsoAwaitGrid(q qsolog.QSO) {
	w := &s.qsoGrids
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	for id, x := range w.m {
		if now.Sub(x.at) > qsoGridWaitTTL {
			delete(w.m, id)
		}
	}
	if w.m == nil {
		w.m = map[int64]qsoGridWait{}
	}
	if len(w.m) < qsoGridWaitMax {
		w.m[q.ID] = qsoGridWait{q.Call, now}
	}
}

// qsoGridsArrived is called when hamdb.org answered: it stores the grids of the awaited QSOs that are still the
// same call with no grid.
func (s *Server) qsoGridsArrived() {
	type fill struct {
		id         int64
		call, grid string
	}
	var fills []fill
	w := &s.qsoGrids
	w.mu.Lock()
	for id, x := range w.m {
		if g, cached, _ := s.hamdbPeekGrid(x.call); cached {
			delete(w.m, id)
			if g != "" {
				fills = append(fills, fill{id, x.call, g})
			}
		}
	}
	w.mu.Unlock()
	for _, f := range fills {
		if _, err := s.d.Store.SetQSOGridIfEmpty(f.id, f.call, f.grid); err != nil {
			s.d.Logger.Printf("qso grid: %v", err)
		}
	}
}

// hamdbPeekGrid is hamdbGrid without queueing a lookup.
func (s *Server) hamdbPeekGrid(call string) (grid string, cached, ok bool) {
	if s.d.HamDB == nil {
		return "", false, false
	}
	in, ok, cached := s.d.HamDB.Peek(baseCall(call))
	if ok {
		grid, _ = qsolog.NormalizeGrid(in.Grid)
	}
	return grid, cached, ok
}

// qsoFilter reads the list and export filters of a query string.
func qsoFilter(w http.ResponseWriter, r *http.Request) (qsolog.Filter, bool) {
	v := r.URL.Query()
	rg, err := qsolog.ParseRange(v.Get("from"), v.Get("to"))
	if err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return qsolog.Filter{}, false
	}
	f := qsolog.Filter{Q: v.Get("q"), Call: v.Get("call"), Mode: qsolog.BaseMode(v.Get("mode")), Range: rg,
		Open: v.Get("open") == "1", Ended: v.Get("ended") == "1", SinceExport: v.Get("since") == "last" || v.Get("sinceExport") == "1",
		NoBand: v.Get("noband") == "1", SkipNoBand: v.Get("skipNoBand") == "1"}
	if f.Mode != "" && !qsolog.KnownMode(f.Mode) {
		writeErr(w, 400, "bad_request", "unknown mode")
		return f, false
	}
	return f, true
}

func (s *Server) handleQSOList(w http.ResponseWriter, r *http.Request, _ store.User) {
	f, ok := qsoFilter(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	offset = max(offset, 0)
	items, total, err := s.d.Store.ListQSOs(f, limit, offset)
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

// qsoInput is the body of POST and PUT /api/qso: the QSO and, to save a duplicate on purpose, force.
type qsoInput struct {
	qsolog.QSO
	// Grid shadows QSO.Grid to tell an absent grid (a PUT keeps the stored one, which may have arrived from hamdb.org
	// since the client loaded the QSO) from an empty one (cleared on purpose).
	Grid  *string `json:"grid"`
	Force bool    `json:"force"`
}

// qsoSaveErr answers the errors of saving a QSO.
func (s *Server) qsoSaveErr(w http.ResponseWriter, err error) {
	var dup *store.DuplicateQSOError
	switch {
	case errors.As(err, &dup):
		writeJSON(w, 409, map[string]any{"error": "a QSO with this call and start time is logged already", "code": "duplicate_qso", "existingId": dup.ID})
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "not_found", "no such QSO")
	case errors.Is(err, qsolog.ErrInvalid):
		writeErr(w, 400, "bad_request", trimInvalid(err))
	default:
		s.internal(w, err)
	}
}

// qsoNeedsBand answers 400 band_required for a finished QSO with no band (QRZ.com drops such records) and reports whether it did.
func qsoNeedsBand(w http.ResponseWriter, q qsolog.QSO) bool {
	if q.TimeOff == nil || q.Band != "" {
		return false
	}
	writeErr(w, 400, "band_required", "pick the band (or a frequency): QRZ drops QSOs without one")
	return true
}

func trimInvalid(err error) string {
	return err.Error()[len(qsolog.ErrInvalid.Error())+2:]
}

// stationCallsign is the node's callsign ("" when unknown).
func (s *Server) stationCallsign(r *http.Request) string {
	if s.d.Node == nil {
		return ""
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.Station(ctx)
	if err != nil {
		return ""
	}
	return st.Callsign
}

func (s *Server) handleQSOCreate(w http.ResponseWriter, r *http.Request, u store.User) {
	var in qsoInput
	if !decode(w, r, &in, false) {
		return
	}
	q := in.QSO
	if in.Grid != nil {
		q.Grid = *in.Grid
	}
	if q.StationCallsign == "" {
		q.StationCallsign = s.stationCallsign(r)
	}
	if err := q.Normalize(); err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if qsoNeedsBand(w, q) {
		return
	}
	awaited := s.qsoFillGrid(r, &q)
	got, err := s.d.Store.AddQSO(q, in.Force)
	if err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if awaited {
		s.qsoAwaitGrid(got)
	}
	s.audit(u, "qso.add", map[string]any{"id": got.ID, "call": got.Call, "open": got.TimeOff == nil})
	writeJSON(w, 201, got)
}

func (s *Server) handleQSOGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	got, err := s.d.Store.GetQSO(id)
	if err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	writeJSON(w, 200, got)
}

func (s *Server) handleQSOUpdate(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in qsoInput
	if !decode(w, r, &in, false) {
		return
	}
	q := in.QSO
	q.ID = id
	if err := q.Normalize(); err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if qsoNeedsBand(w, q) {
		return
	}
	if in.Grid != nil {
		q.Grid = *in.Grid
	}
	awaited := false
	if prev, err := s.d.Store.GetQSO(id); err == nil {
		if in.Grid == nil {
			q.Grid = prev.Grid
		}
		if prev.Call != q.Call { // a new call gets the grid of its owner
			awaited = s.qsoFillGrid(r, &q)
		}
	}
	got, err := s.d.Store.UpdateQSO(q, in.Force)
	if err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if awaited {
		s.qsoAwaitGrid(got)
	}
	if got.TimeOff != nil { // the autosave of a QSO in progress is not audited
		s.audit(u, "qso.update", map[string]any{"id": got.ID, "call": got.Call})
	}
	writeJSON(w, 200, got)
}

func (s *Server) handleQSODelete(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.d.Store.DeleteQSO(id); err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	s.audit(u, "qso.delete", map[string]any{"id": id})
	noContent(w)
}

// handleQSOEnd sets TIME_OFF to now (or to the optional "at" of the body, never before the start).
func (s *Server) handleQSOEnd(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		At *time.Time `json:"at"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	q, err := s.d.Store.GetQSO(id)
	if err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if q.TimeOff != nil {
		writeJSON(w, 200, q) // already ended
		return
	}
	at := time.Now().UTC()
	if in.At != nil {
		at = *in.At
	}
	if at.Before(q.TimeOn) {
		at = q.TimeOn
	}
	q.TimeOff = &at
	if err := q.Normalize(); err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	if qsoNeedsBand(w, q) {
		return
	}
	got, err := s.d.Store.UpdateQSO(q, true)
	if err != nil {
		s.qsoSaveErr(w, err)
		return
	}
	s.audit(u, "qso.end", map[string]any{"id": got.ID, "call": got.Call})
	writeJSON(w, 200, got)
}

// handleQSODefaults gives the log dialog what the node knows: its callsign, its frequency and band, the band and frequency of the last QSO that has a band (for a node that does not know its frequency), the grid square of the
// own callsign (from hamdb.org, else the last QSO), the own calls and DMR/NXDN IDs (the log does not prefill them as the other station) and whether the clock is synchronized (null when that is not known).
func (s *Server) handleQSODefaults(w http.ResponseWriter, r *http.Request, _ store.User) {
	out := map[string]any{"stationCallsign": s.stationCallsign(r), "gridSquare": "", "frequencyMHz": 0.0, "band": "", "lastBand": "", "lastFreqMHz": 0.0, "clockSynced": nil, "ownCalls": []string{}, "ownIds": []string{}}
	if calls, ids := s.ownCalls(r); len(calls)+len(ids) > 0 {
		out["ownCalls"], out["ownIds"] = calls, ids
	}
	if s.d.Node != nil {
		ctx, cancel := nodeCtx(r)
		if st, err := s.d.Node.Station(ctx); err == nil {
			f := st.Radio.FrequencyMHz
			if f == 0 && st.Radio.MMDVM != nil {
				f = float64(st.Radio.MMDVM.RXFreqHz) / 1e6
			}
			out["frequencyMHz"], out["band"] = f, qsolog.BandFor(f)
		}
		cancel()
	}
	if b, f, err := s.d.Store.LastQSOBand(); err == nil {
		out["lastBand"], out["lastFreqMHz"] = b, f
	}
	if g, _, _ := s.hamdbGrid(s.stationCallsign(r)); g != "" {
		out["gridSquare"] = g
	} else if g, err := s.d.Store.LastQSOGrid(); err == nil {
		out["gridSquare"] = g
	}
	if s.d.SysHost != nil {
		if hs, err := s.d.SysHost.HostStatus(r.Context()); err == nil && hs.TimeAvail {
			out["clockSynced"] = hs.NTPSynchronized
		}
	}
	writeJSON(w, 200, out)
}

// qsoLookupWait is how long the lookup for the log dialogs waits for hamdb.org; after that it gives what it has.
const qsoLookupWait = 4 * time.Second

// handleQSOLookup gives the name (and grid, when known) of the call in ?call= for the log dialogs, which fill an empty
// Name and Grid with it when the Call field loses focus. The name is the full name, as "Now calling" and the Log QSO
// prefill have it. The radioid.net user list comes first (name, no grid); a call that is not in it, or whose grid is not
// known, is looked up on hamdb.org (cache first, else one live request, which is cached and which a person asked for, so
// the daily cap does not apply). The wait for hamdb.org is bounded: on a timeout or a failure the answer holds what is
// known. The station's own call (and a call that is not one) gets an empty answer.
func (s *Server) handleQSOLookup(w http.ResponseWriter, r *http.Request, _ store.User) {
	out := map[string]string{"name": "", "grid": ""}
	raw := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("call")))
	call := baseCall(raw)
	if !hamdb.ValidCall(call) {
		writeJSON(w, 200, out)
		return
	}
	if calls, _ := s.ownCalls(r); isOwnCall(raw, calls) {
		writeJSON(w, 200, out)
		return
	}
	if s.d.RadioID != nil {
		if u, ok := s.d.RadioID.ByCallsign(call); ok {
			if out["name"] = u.Name(); out["name"] != "" {
				out["source"] = "radioid.net"
			}
		}
	}
	if s.d.HamDB != nil && s.d.HamDB.Enabled() {
		ctx, cancel := context.WithTimeout(r.Context(), qsoLookupWait)
		defer cancel()
		if in, ok := s.d.HamDB.LookupLive(ctx, call); ok {
			if out["name"] == "" {
				if out["name"] = strings.TrimSpace(in.Name); out["name"] != "" {
					out["source"] = "hamdb.org"
				}
			}
			out["grid"], _ = qsolog.NormalizeGrid(in.Grid)
		}
	}
	writeJSON(w, 200, out)
}

// handleQSOExport downloads the finished QSOs of the filter as ADIF or CSV and, unless mark=0, marks them exported.
func (s *Server) handleQSOExport(w http.ResponseWriter, r *http.Request, u store.User) {
	f, ok := qsoFilter(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "adif"
	}
	if format != "adif" && format != "csv" {
		writeErr(w, 400, "bad_request", "format is adif or csv")
		return
	}
	mark := r.URL.Query().Get("mark") != "0"
	if mark && r.Header.Get(auth.CSRFHeader) != "1" { // marking changes data: only the app (or a script that says so) may
		writeErr(w, 403, "csrf", "missing "+auth.CSRFHeader+" header")
		return
	}
	qs, err := s.d.Store.ExportQSOs(f, mark)
	if err != nil {
		s.internal(w, err)
		return
	}
	now := time.Now().UTC()
	name := "nodespot-qso-" + now.Format("20060102-150405")
	if format == "adif" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		name += ".adi"
	} else {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		name += ".csv"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("X-QSO-Count", strconv.Itoa(len(qs)))
	if format == "adif" {
		err = qsolog.WriteADIF(w, qs, qsolog.ADIFOptions{Version: s.d.Version, Created: now})
	} else {
		err = qsolog.WriteCSV(w, qs)
	}
	if err != nil {
		s.d.Logger.Printf("qso export: %v", err)
	}
	s.audit(u, "qso.export", map[string]any{"format": format, "count": len(qs), "marked": mark, "skipNoBand": f.SkipNoBand})
}

// qsoImportMaxErrors is how many skipped records the import answer lists (skipped counts them all).
const qsoImportMaxErrors = 50

// handleQSOImport reads an ADIF file (multipart/form-data, field "file", as the backup upload) into the log. Duplicates (same
// call, start minute, mode family and, when both have one, band) are skipped; imported QSOs count as exported.
func (s *Server) handleQSOImport(w http.ResponseWriter, r *http.Request, u store.User) {
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		writeErr(w, 400, "bad_request", "multipart/form-data with a file field expected")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, qsolog.MaxADIFBytes+(1<<20))
	mr := multipart.NewReader(r.Body, params["boundary"])
	tooLarge := func(err error) bool {
		var mbe *http.MaxBytesError
		return errors.Is(err, qsolog.ErrADIFTooLarge) || errors.As(err, &mbe)
	}
	var in *qsolog.ADIFImport
	for in == nil {
		part, err := mr.NextPart()
		if err == io.EOF {
			writeErr(w, 400, "bad_request", "no file in the upload")
			return
		}
		if err != nil {
			if tooLarge(err) {
				writeErr(w, 413, "too_large", "the ADIF file is larger than 10 MB")
				return
			}
			writeErr(w, 400, "bad_request", "invalid upload")
			return
		}
		if part.FormName() != "file" {
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		in, err = qsolog.ParseADIF(part)
		switch {
		case err == nil:
		case tooLarge(err):
			writeErr(w, 413, "too_large", "the ADIF file is larger than 10 MB")
			return
		case errors.Is(err, qsolog.ErrADIFTooManyRecords):
			writeErr(w, 413, "too_many_records", err.Error())
			return
		case errors.Is(err, qsolog.ErrADIFEmpty):
			writeErr(w, 400, "bad_request", "no ADIF records found; is this an .adi file?")
			return
		default:
			writeErr(w, 400, "bad_request", "invalid upload")
			return
		}
	}
	imported, dups, err := s.d.Store.ImportQSOs(in.QSOs)
	if err != nil {
		s.internal(w, err)
		return
	}
	errs := in.Errors
	if len(errs) > qsoImportMaxErrors {
		errs = errs[:qsoImportMaxErrors]
	}
	if errs == nil {
		errs = []qsolog.ImportError{}
	}
	s.audit(u, "qso.import", map[string]any{"imported": imported, "duplicates": dups, "skipped": len(in.Errors)})
	writeJSON(w, 200, map[string]any{"imported": imported, "duplicates": dups, "skipped": len(in.Errors), "errors": errs})
}
