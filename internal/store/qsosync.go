package store

import (
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

// Tombstone is a deleted QSO as the sync sends it.
type Tombstone struct {
	UID       string    `json:"uid"`
	DeletedAt time.Time `json:"deletedAt"`
}

// SyncPage is one page of changes.
type SyncPage struct {
	QSOs    []qsolog.QSO `json:"qsos"`
	Deleted []Tombstone  `json:"deleted"`
	Next    int64        `json:"next"`
	More    bool         `json:"more"`
	Epoch   string       `json:"epoch"`
}

// SyncResult counts what ApplySync did.
type SyncResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Merged  int `json:"merged"`
	Deleted int `json:"deleted"`
	Skipped int `json:"skipped"`
}

// SyncPageMax is the most items (QSOs and tombstones together) of one page.
const SyncPageMax = 500

// SyncEpoch is the random id of this QSO log (made by the migration); a peer starts its cursors over when it changes.
func (s *Store) SyncEpoch() (string, error) {
	var e string
	err := s.qdb.QueryRow(`SELECT epoch FROM qso_sync_meta LIMIT 1`).Scan(&e)
	return e, err
}

// QSOSeq is the largest change number of the QSOs and the tombstones (0 for an empty log).
func (s *Store) QSOSeq() (int64, error) {
	var n int64
	err := s.qdb.QueryRow(`SELECT MAX(m) FROM (SELECT COALESCE(MAX(seq),0) AS m FROM qsos UNION ALL SELECT COALESCE(MAX(seq),0) FROM qso_tombstones)`).Scan(&n)
	return n, err
}

// SyncChanges returns the finished QSOs and the tombstones with seq > since, merged in seq order, at most limit items (limit <= 0
// or above SyncPageMax: SyncPageMax). QSOs in progress are left out (ending one is a change). Next is the largest seq returned
// (since when nothing is), More says whether more items follow. The exported_at and id of a QSO are local and not sent.
func (s *Store) SyncChanges(since int64, limit int) (SyncPage, error) {
	if limit <= 0 || limit > SyncPageMax {
		limit = SyncPageMax
	}
	page := SyncPage{QSOs: []qsolog.QSO{}, Deleted: []Tombstone{}, Next: since}
	tx, err := s.qdb.Begin()
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if page.Epoch, err = s.epochTx(tx); err != nil {
		return page, err
	}
	type item struct {
		seq int64
		q   *qsolog.QSO
		t   *Tombstone
	}
	var items []item
	rows, err := tx.Query(`SELECT `+qsoCols+`,seq FROM qsos WHERE time_off IS NOT NULL AND seq>? ORDER BY seq LIMIT ?`, since, limit)
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var seq int64
		q, err := scanQSO(seqScanner{rows, &seq})
		if err != nil {
			rows.Close()
			return page, err
		}
		q.ID, q.ExportedAt = 0, nil
		items = append(items, item{seq: seq, q: &q})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	rows, err = tx.Query(`SELECT uid,deleted_at,seq FROM qso_tombstones WHERE seq>? ORDER BY seq LIMIT ?`, since, limit)
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var t Tombstone
		var d, seq int64
		if err := rows.Scan(&t.UID, &d, &seq); err != nil {
			rows.Close()
			return page, err
		}
		t.DeletedAt = time.UnixMilli(d).UTC()
		items = append(items, item{seq: seq, t: &t})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	if len(items) > limit {
		items = items[:limit]
	}
	for _, it := range items {
		page.Next = it.seq
		if it.q != nil {
			page.QSOs = append(page.QSOs, *it.q)
		} else {
			page.Deleted = append(page.Deleted, *it.t)
		}
	}
	var more int
	if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM (SELECT 1 FROM qsos WHERE time_off IS NOT NULL AND seq>? LIMIT 1))
		+(SELECT COUNT(*) FROM (SELECT 1 FROM qso_tombstones WHERE seq>? LIMIT 1))`, page.Next, page.Next).Scan(&more); err != nil {
		return page, err
	}
	page.More = more > 0
	return page, tx.Commit()
}

func (s *Store) epochTx(tx *sql.Tx) (string, error) {
	var e string
	err := tx.QueryRow(`SELECT epoch FROM qso_sync_meta LIMIT 1`).Scan(&e)
	return e, err
}

// seqScanner reads the columns of qsoCols and then one more number from a row.
type seqScanner struct {
	r   rowScanner
	seq *int64
}

func (s seqScanner) Scan(dest ...any) error { return s.r.Scan(append(dest, s.seq)...) }

// setQSOFieldsSQL sets every field that a QSO from another node brings; the arguments are in the order of qsoFieldArgs. The
// export state stays this node's own, but an edit from the other node must be offered for export here again: exported_at is
// kept below updated_at (MIN with 0, never exported, stays 0).
const setQSOFieldsSQL = `uid=?,call=?,time_on=?,time_off=?,mode=?,tg=?,link=?,dmr_id=?,freq_mhz=?,band=?,rst_sent=?,rst_rcvd=?,name=?,notes=?,station_callsign=?,my_grid=?,grid=?,created_at=?,updated_at=?,exported_at=MIN(exported_at,?)`

// qsoFieldArgs are the arguments of setQSOFieldsSQL; the last is updated-1 (see there). A new QSO is inserted with its own last
// argument replaced by 0: never exported here.
func qsoFieldArgs(uid string, q qsolog.QSO, created, updated int64) []any {
	return []any{uid, q.Call, ts(q.TimeOn), offArg(q), q.Mode, q.TG, q.Link, q.DMRID, q.FreqMHz, q.Band, q.RSTSent, q.RSTRcvd,
		q.Name, q.Notes, q.StationCallsign, q.MyGrid, q.Grid, created, updated, updated - 1}
}

// ApplySync applies the changes of another node in one transaction (docs/QSO_SYNC.md section 5): first the QSOs, in the order
// given, then the tombstones. A page of the sender is ordered by seq within each kind, and a QSO and a tombstone of one uid are
// never both current on the sender, so the two lists do not depend on each other; each side's checks (tombstone against updated_at)
// give the same result in either order. Every node offers every QSO for export: a new one comes in never exported, an edit makes
// a QSO due for export again (docs/QSO_SYNC.md, open question on QRZ duplicates).
func (s *Store) ApplySync(qs []qsolog.QSO, del []Tombstone) (SyncResult, error) {
	var res SyncResult
	tx, err := s.qdb.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	for _, in := range qs {
		if err := applyQSO(tx, in, &res); err != nil {
			return res, err
		}
	}
	for _, t := range del {
		if err := applyTombstone(tx, t, &res); err != nil {
			return res, err
		}
	}
	return res, tx.Commit()
}

func applyQSO(tx *sql.Tx, in qsolog.QSO, res *SyncResult) error {
	if !qsolog.ValidUID(in.UID) || in.TimeOff == nil || in.UpdatedAt.IsZero() || in.UpdatedAt.UnixMilli() <= 0 {
		res.Skipped++
		return nil
	}
	q := in // a copy: Normalize rewrites the fields (TimeOff is a pointer, but Normalize replaces it)
	if err := q.Normalize(); err != nil || q.TimeOff == nil {
		res.Skipped++
		return nil
	}
	updated := in.UpdatedAt.UnixMilli()
	created := in.CreatedAt.UnixMilli()
	if created <= 0 || created > updated {
		created = updated
	}
	// 1. a tombstone here that is not older
	var deletedAt int64
	err := tx.QueryRow(`SELECT deleted_at FROM qso_tombstones WHERE uid=?`, q.UID).Scan(&deletedAt)
	tombstoned := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if tombstoned && deletedAt >= updated {
		res.Skipped++
		return nil
	}
	// 2. the same uid here
	var id, local int64
	err = tx.QueryRow(`SELECT id,updated_at FROM qsos WHERE uid=?`, q.UID).Scan(&id, &local)
	if err == nil {
		if updated <= local {
			res.Skipped++
			return nil
		}
		if _, err := tx.Exec(`UPDATE qsos SET `+setQSOFieldsSQL+`,seq=`+nextSeqSQL+` WHERE id=?`, append(qsoFieldArgs(q.UID, q, created, updated), id)...); err != nil {
			return err
		}
		res.Updated++
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// 3. the same contact here (a finished QSO)
	if m, ok, err := sameInTx(tx, q, true); err != nil {
		return err
	} else if ok {
		uid := m.UID
		if q.UID < uid {
			uid = q.UID
		}
		var other int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM qsos WHERE uid=? AND id<>?`, uid, m.ID).Scan(&other); err != nil {
			return err
		}
		if other > 0 {
			res.Skipped++
			return nil
		}
		// The newer edit's fields win on both nodes; on a tie the smaller incoming uid wins, so both pick the same side. The
		// older created_at is kept so both nodes end with the same record.
		if updated > m.UpdatedAt || (updated == m.UpdatedAt && q.UID < m.UID) {
			var lc int64
			if err := tx.QueryRow(`SELECT created_at FROM qsos WHERE id=?`, m.ID).Scan(&lc); err != nil {
				return err
			}
			if lc < created {
				created = lc
			}
			_, err = tx.Exec(`UPDATE qsos SET `+setQSOFieldsSQL+`,seq=`+nextSeqSQL+` WHERE id=?`, append(qsoFieldArgs(uid, q, created, updated), m.ID)...)
		} else {
			_, err = tx.Exec(`UPDATE qsos SET uid=?,created_at=MIN(created_at,?),seq=`+nextSeqSQL+` WHERE id=?`, uid, created, m.ID)
		}
		if err != nil {
			return err
		}
		res.Merged++
		return nil
	}
	// 4. new
	if _, err := tx.Exec(`INSERT INTO qsos(uid,call,time_on,time_off,mode,tg,link,dmr_id,freq_mhz,band,rst_sent,rst_rcvd,name,notes,station_callsign,my_grid,grid,created_at,updated_at,exported_at,seq)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,`+nextSeqSQL+`)`, qsoFieldArgs(q.UID, q, created, updated)[:19]...); err != nil {
		return err
	}
	if tombstoned { // a newer edit than the delete: the QSO is back; the tombstone goes after the insert, which took the next seq
		if _, err := tx.Exec(`DELETE FROM qso_tombstones WHERE uid=?`, q.UID); err != nil {
			return err
		}
	}
	res.Added++
	return nil
}

func applyTombstone(tx *sql.Tx, t Tombstone, res *SyncResult) error {
	if !qsolog.ValidUID(t.UID) || t.DeletedAt.IsZero() || t.DeletedAt.UnixMilli() <= 0 {
		res.Skipped++
		return nil
	}
	d := t.DeletedAt.UnixMilli()
	var id, updated int64
	err := tx.QueryRow(`SELECT id,updated_at FROM qsos WHERE uid=?`, t.UID).Scan(&id, &updated)
	have := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if have && updated > d { // an edit here after the delete wins
		res.Skipped++
		return nil
	}
	var cur int64
	err = tx.QueryRow(`SELECT deleted_at FROM qso_tombstones WHERE uid=?`, t.UID).Scan(&cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// the tombstone gets its seq before the row goes (see DeleteQSO)
		if _, err := tx.Exec(`INSERT INTO qso_tombstones(uid,deleted_at,seq) VALUES (?,?,`+nextSeqSQL+`)`, t.UID, d); err != nil {
			return err
		}
	case err != nil:
		return err
	case have: // the row came back with a tombstone left (it should not): the delete is news again
		if _, err := tx.Exec(`UPDATE qso_tombstones SET deleted_at=MAX(deleted_at,?),seq=`+nextSeqSQL+` WHERE uid=?`, d, t.UID); err != nil {
			return err
		}
	default:
		if _, err := tx.Exec(`UPDATE qso_tombstones SET deleted_at=MAX(deleted_at,?) WHERE uid=?`, d, t.UID); err != nil {
			return err
		}
	}
	if have {
		if _, err := tx.Exec(`DELETE FROM qsos WHERE id=?`, id); err != nil {
			return err
		}
		res.Deleted++
	}
	return nil
}
