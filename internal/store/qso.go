package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

// DuplicateQSOError: a QSO with the same call and start time exists (ID).
type DuplicateQSOError struct{ ID int64 }

func (e *DuplicateQSOError) Error() string {
	return fmt.Sprintf("store: a QSO with this call and start time exists (id %d)", e.ID)
}

// nextSeqSQL is the next change number: one more than the largest seq of qsos and qso_tombstones together.
const nextSeqSQL = `(SELECT MAX(m)+1 FROM (SELECT COALESCE(MAX(seq),0) AS m FROM qsos UNION ALL SELECT COALESCE(MAX(seq),0) FROM qso_tombstones))`

const qsoCols = `id,uid,call,time_on,time_off,mode,tg,link,dmr_id,freq_mhz,band,rst_sent,rst_rcvd,name,notes,station_callsign,my_grid,created_at,updated_at,exported_at,grid`

// newUID makes a random QSO uid.
func newUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand does not fail on a working system
	}
	return hex.EncodeToString(b[:])
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func scanQSO(r rowScanner) (qsolog.QSO, error) {
	var q qsolog.QSO
	var on int64
	var off sql.NullInt64
	var c, u, e int64
	err := r.Scan(&q.ID, &q.UID, &q.Call, &on, &off, &q.Mode, &q.TG, &q.Link, &q.DMRID, &q.FreqMHz, &q.Band, &q.RSTSent, &q.RSTRcvd,
		&q.Name, &q.Notes, &q.StationCallsign, &q.MyGrid, &c, &u, &e, &q.Grid)
	if err != nil {
		return q, err
	}
	q.TimeOn = fromTS(on)
	if off.Valid {
		t := fromTS(off.Int64)
		q.TimeOff = &t
	}
	q.CreatedAt, q.UpdatedAt = time.UnixMilli(c).UTC(), time.UnixMilli(u).UTC()
	if e > 0 {
		t := time.UnixMilli(e).UTC()
		q.ExportedAt = &t
	}
	return q, nil
}

func qsoWhere(f qsolog.Filter) (string, []any) {
	w, args := ` WHERE 1=1`, []any{}
	if f.Q != "" {
		w += ` AND call LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscape(strings.ToUpper(strings.TrimSpace(f.Q)))+"%")
	}
	if c := strings.ToUpper(strings.TrimSpace(f.Call)); c != "" {
		w += ` AND call=?`
		args = append(args, c)
	}
	if f.Mode != "" {
		w += ` AND mode=?`
		args = append(args, qsolog.BaseMode(f.Mode))
	}
	if !f.From.IsZero() {
		w += ` AND time_on>=?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		w += ` AND time_on<?`
		args = append(args, ts(f.To))
	}
	if f.Open {
		w += ` AND time_off IS NULL`
	}
	if f.Ended {
		w += ` AND time_off IS NOT NULL`
	}
	if f.SinceExport {
		w += ` AND (exported_at=0 OR updated_at>exported_at)`
	}
	if f.NoBand {
		w += ` AND band=''`
	}
	if f.SkipNoBand {
		w += ` AND band<>''`
	}
	return w, args
}

// ListQSOs returns a page of the QSOs that match f, newest first, and how many match in all.
func (s *Store) ListQSOs(f qsolog.Filter, limit, offset int) ([]qsolog.QSO, int, error) {
	w, args := qsoWhere(f)
	var total int
	if err := s.qdb.QueryRow(`SELECT COUNT(*) FROM qsos`+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + qsoCols + ` FROM qsos` + w + ` ORDER BY time_on DESC, id DESC`
	if limit > 0 {
		q += ` LIMIT ? OFFSET ?`
		args = append(args, limit, offset)
	}
	rows, err := s.qdb.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []qsolog.QSO{}
	for rows.Next() {
		x, err := scanQSO(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// GetQSO returns one QSO.
func (s *Store) GetQSO(id int64) (qsolog.QSO, error) {
	x, err := scanQSO(s.qdb.QueryRow(`SELECT `+qsoCols+` FROM qsos WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// dupQSO returns the id of another QSO with the same call and start time, 0 for none. An empty call never clashes.
func (s *Store) dupQSO(q qsolog.QSO, except int64) (int64, error) {
	if q.Call == "" {
		return 0, nil
	}
	var id int64
	err := s.qdb.QueryRow(`SELECT id FROM qsos WHERE call=? AND time_on=? AND id<>? ORDER BY id LIMIT 1`, q.Call, ts(q.TimeOn), except).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func offArg(q qsolog.QSO) any {
	if q.TimeOff == nil {
		return nil
	}
	return ts(*q.TimeOff)
}

// AddQSO inserts a validated QSO. Unless force is set, a QSO with the same call and start time is a *DuplicateQSOError.
func (s *Store) AddQSO(q qsolog.QSO, force bool) (qsolog.QSO, error) {
	if !force {
		if id, err := s.dupQSO(q, 0); err != nil {
			return q, err
		} else if id != 0 {
			return q, &DuplicateQSOError{ID: id}
		}
	}
	now := ms(time.Now())
	res, err := s.qdb.Exec(`INSERT INTO qsos(uid,call,time_on,time_off,mode,tg,link,dmr_id,freq_mhz,band,rst_sent,rst_rcvd,name,notes,station_callsign,my_grid,created_at,updated_at,grid,seq)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,`+nextSeqSQL+`)`, newUID(), q.Call, ts(q.TimeOn), offArg(q), q.Mode, q.TG, q.Link, q.DMRID, q.FreqMHz, q.Band,
		q.RSTSent, q.RSTRcvd, q.Name, q.Notes, q.StationCallsign, q.MyGrid, now, now, q.Grid)
	if err != nil {
		return q, err
	}
	id, _ := res.LastInsertId()
	return s.GetQSO(id)
}

// UpdateQSO replaces the editable fields of QSO q.ID; the change counts as an edit since the last export.
func (s *Store) UpdateQSO(q qsolog.QSO, force bool) (qsolog.QSO, error) {
	if !force {
		if id, err := s.dupQSO(q, q.ID); err != nil {
			return q, err
		} else if id != 0 {
			return q, &DuplicateQSOError{ID: id}
		}
	}
	res, err := s.qdb.Exec(`UPDATE qsos SET call=?,time_on=?,time_off=?,mode=?,tg=?,link=?,dmr_id=?,freq_mhz=?,band=?,rst_sent=?,rst_rcvd=?,
		name=?,notes=?,station_callsign=?,my_grid=?,grid=?,updated_at=MAX(?, exported_at+1),seq=`+nextSeqSQL+` WHERE id=?`, q.Call, ts(q.TimeOn), offArg(q), q.Mode, q.TG, q.Link, q.DMRID,
		q.FreqMHz, q.Band, q.RSTSent, q.RSTRcvd, q.Name, q.Notes, q.StationCallsign, q.MyGrid, q.Grid, ms(time.Now()), q.ID)
	if err != nil {
		return q, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return q, ErrNotFound
	}
	return s.GetQSO(q.ID)
}

// DeleteQSO removes a QSO and leaves a tombstone, so the delete reaches the nodes that sync the log. The tombstone gets its
// number before the row goes: the number must stay above every number a peer may have seen.
func (s *Store) DeleteQSO(id int64) error {
	tx, err := s.qdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uid string
	if err := tx.QueryRow(`SELECT uid FROM qsos WHERE id=?`, id).Scan(&uid); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO qso_tombstones(uid,deleted_at,seq) VALUES (?,?,`+nextSeqSQL+`)`, uid, ms(time.Now())); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM qsos WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ExportQSOs returns the finished QSOs that match f, oldest first (open ones are never exported). With mark they are
// marked exported now, in the same transaction.
func (s *Store) ExportQSOs(f qsolog.Filter, mark bool) ([]qsolog.QSO, error) {
	f.Ended, f.Open = true, false
	w, args := qsoWhere(f)
	tx, err := s.qdb.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+qsoCols+` FROM qsos`+w+` ORDER BY time_on, id`, args...)
	if err != nil {
		return nil, err
	}
	out := []qsolog.QSO{}
	for rows.Next() {
		x, err := scanQSO(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if mark && len(out) > 0 {
		now := ms(time.Now())
		for _, x := range out {
			if _, err := tx.Exec(`UPDATE qsos SET exported_at=MAX(?, updated_at) WHERE id=?`, now, x.ID); err != nil {
				return nil, err
			}
		}
	}
	return out, tx.Commit()
}

// LastQSOGrid is the own grid square of the newest QSO that has one ("" for none).
func (s *Store) LastQSOGrid() (string, error) {
	var g string
	err := s.qdb.QueryRow(`SELECT my_grid FROM qsos WHERE my_grid<>'' ORDER BY id DESC LIMIT 1`).Scan(&g)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return g, err
}

// LastQSOBand is the band and frequency (0 when none) of the newest QSO that has a band ("" for none).
func (s *Store) LastQSOBand() (band string, freqMHz float64, err error) {
	err = s.qdb.QueryRow(`SELECT band,freq_mhz FROM qsos WHERE band<>'' ORDER BY id DESC LIMIT 1`).Scan(&band, &freqMHz)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	return band, freqMHz, err
}

// SetQSOGridIfEmpty stores grid on QSO id when it still has call and no grid; it reports whether it did.
func (s *Store) SetQSOGridIfEmpty(id int64, call, grid string) (bool, error) {
	res, err := s.qdb.Exec(`UPDATE qsos SET grid=?,updated_at=MAX(?, exported_at+1),seq=`+nextSeqSQL+` WHERE id=? AND call=? AND grid=''`, grid, ms(time.Now()), id, call)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
