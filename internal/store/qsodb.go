package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/w1jar/nodespot/internal/qsolog"
)

// QSOFileName is the QSO log's database, in the data directory next to nodespot.db. It is its own file so a backup can carry
// it, and a restore can merge it, apart from the settings database.
const QSOFileName = "qso.db"

// qsoMigrations are the migrations of qso.db (its own schema_version). Version 1 is the table that 1.4.7 and 1.4.8 had
// in nodespot.db (migrations 12 and 13 there). Times are UTC: time_on and time_off in seconds, the bookkeeping times in
// milliseconds. time_off NULL is a QSO in progress; exported_at 0 is never exported.
var qsoMigrations = []string{
	`CREATE TABLE qsos (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		call TEXT NOT NULL DEFAULT '',
		time_on INTEGER NOT NULL,
		time_off INTEGER,
		mode TEXT NOT NULL,
		tg TEXT NOT NULL DEFAULT '',
		link TEXT NOT NULL DEFAULT '',
		dmr_id TEXT NOT NULL DEFAULT '',
		freq_mhz REAL NOT NULL DEFAULT 0,
		band TEXT NOT NULL DEFAULT '',
		rst_sent TEXT NOT NULL DEFAULT '',
		rst_rcvd TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL DEFAULT '',
		notes TEXT NOT NULL DEFAULT '',
		station_callsign TEXT NOT NULL DEFAULT '',
		my_grid TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		exported_at INTEGER NOT NULL DEFAULT 0,
		grid TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX qsos_time ON qsos(time_on);
	CREATE INDEX qsos_call ON qsos(call, time_on);`,
}

func openQSODB(path string) (*sql.DB, error) {
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		db.Close()
		return nil, err
	}
	var cur int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&cur); err != nil {
		db.Close()
		return nil, err
	}
	if cur > len(qsoMigrations) {
		db.Close()
		return nil, fmt.Errorf("store: %s schema %d is newer than this build (%d)", QSOFileName, cur, len(qsoMigrations))
	}
	for i := cur; i < len(qsoMigrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			db.Close()
			return nil, err
		}
		if _, err := tx.Exec(qsoMigrations[i]); err != nil {
			tx.Rollback()
			db.Close()
			return nil, fmt.Errorf("store: %s migration %d: %w", QSOFileName, i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version(version) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			db.Close()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

// MergeResult counts what a merge of QSOs did.
type MergeResult struct {
	// Added were new; Duplicates were the same contact as one in the log (qsolog.SameContact); Skipped are QSOs in progress
	// that could not be taken because one is in progress here already.
	Added, Duplicates, Skipped int
}

type mergeOpts struct {
	// keepTimes keeps created_at, updated_at and exported_at of the QSOs (a move or a restore); else they are new and count as exported
	// (an ADIF import: the QSOs came from an existing log).
	keepTimes bool
	// keepIDs keeps the ids and does not look for duplicates; only for a log that is empty.
	keepIDs bool
}

// dupInTx says whether the log holds the same contact as q (qsolog.SameContact), also among what this transaction added.
func dupInTx(tx *sql.Tx, q qsolog.QSO) (bool, error) {
	minute := ts(q.TimeOn) / 60 * 60
	rows, err := tx.Query(`SELECT mode,band FROM qsos WHERE call=? COLLATE NOCASE AND time_on>=? AND time_on<?`, q.Call, minute, minute+60)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		x := qsolog.QSO{Call: q.Call, TimeOn: q.TimeOn}
		if err := rows.Scan(&x.Mode, &x.Band); err != nil {
			return false, err
		}
		if qsolog.SameContact(q, x) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// mergeQSOs adds qs to the QSO log in one transaction, skipping the contacts the log has. Only one QSO can be in progress:
// an open QSO of qs is added only while the log has none (else it counts as Skipped).
func (s *Store) mergeQSOs(qs []qsolog.QSO, o mergeOpts) (MergeResult, error) {
	var res MergeResult
	tx, err := s.qdb.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	var open int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM qsos WHERE time_off IS NULL`).Scan(&open); err != nil {
		return res, err
	}
	now := ms(time.Now())
	for _, q := range qs {
		if q.TimeOff == nil {
			if open > 0 {
				res.Skipped++
				continue
			}
		}
		if !o.keepIDs {
			dup, err := dupInTx(tx, q)
			if err != nil {
				return res, err
			}
			if dup {
				res.Duplicates++
				continue
			}
		}
		created, updated, exported := now, now, now
		if o.keepTimes {
			created, updated, exported = ms(q.CreatedAt), ms(q.UpdatedAt), 0
			if q.ExportedAt != nil {
				exported = ms(*q.ExportedAt)
			}
			if created <= 0 {
				created = now
			}
			if updated < created {
				updated = created
			}
		}
		var id any
		if o.keepIDs {
			id = q.ID
		}
		if _, err := tx.Exec(`INSERT INTO qsos(id,call,time_on,time_off,mode,tg,link,dmr_id,freq_mhz,band,rst_sent,rst_rcvd,name,notes,station_callsign,my_grid,created_at,updated_at,exported_at,grid)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, q.Call, ts(q.TimeOn), offArg(q), q.Mode, q.TG, q.Link, q.DMRID, q.FreqMHz, q.Band,
			q.RSTSent, q.RSTRcvd, q.Name, q.Notes, q.StationCallsign, q.MyGrid, created, updated, exported, q.Grid); err != nil {
			return res, err
		}
		if q.TimeOff == nil {
			open++
		}
		res.Added++
	}
	return res, tx.Commit()
}

// ImportQSOs adds the QSOs of an ADIF file (finished, normalized) and returns how many were new and how many were skipped as
// duplicates (qsolog.SameContact: the same call, start minute and mode family, and the same band when both have one; this
// includes a QSO of the same file that came earlier). They count as exported: they came from an existing log, so "Since last
// export" does not offer them again.
func (s *Store) ImportQSOs(qs []qsolog.QSO) (imported, duplicates int, err error) {
	r, err := s.mergeQSOs(qs, mergeOpts{})
	return r.Added, r.Duplicates, err
}

// readQSOs reads every QSO of a database (the table qsos in its current layout).
func readQSOs(db *sql.DB) ([]qsolog.QSO, error) {
	rows, err := db.Query(`SELECT ` + qsoCols + ` FROM qsos ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []qsolog.QSO
	for rows.Next() {
		q, err := scanQSO(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// moveLegacyQSOs moves the QSOs of an upgrade (1.4.7 kept them in the table qsos of nodespot.db) into qso.db and then drops that
// table. A restored backup of 1.4.7 brings the table back, so it runs at every start, and the same way: the QSOs go into qso.db
// in one transaction (with their ids and times when qso.db is empty; else new ids, and contacts qso.db has are skipped), and the
// table is dropped only after that commit. A crash between the two repeats the copy at the next start, which finds every
// contact there already and adds none. Migrations 12 and 13 of nodespot.db create the (empty) table on a new install too.
func (s *Store) moveLegacyQSOs() (moved, duplicates int, err error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='qsos'`).Scan(&n); err != nil || n == 0 {
		return 0, 0, err
	}
	qs, err := readQSOs(s.db)
	if err != nil {
		return 0, 0, err
	}
	if len(qs) > 0 {
		var have int
		if err := s.qdb.QueryRow(`SELECT COUNT(*) FROM qsos`).Scan(&have); err != nil {
			return 0, 0, err
		}
		r, err := s.mergeQSOs(qs, mergeOpts{keepTimes: true, keepIDs: have == 0})
		if err != nil {
			return 0, 0, err
		}
		moved, duplicates = r.Added, r.Duplicates
		if r.Skipped > 0 {
			log.Printf("store: %d QSOs in progress of the old QSO log were left out (one is in progress already)", r.Skipped)
		}
	}
	if _, err := s.db.Exec(`DROP TABLE qsos`); err != nil {
		return 0, 0, err
	}
	return moved, duplicates, nil
}

// SnapshotQSO writes a consistent copy of the QSO log to dst (which must not exist) for a backup.
func (s *Store) SnapshotQSO(dst string) error {
	if _, err := s.qdb.Exec(`VACUUM INTO ?`, dst); err != nil {
		return fmt.Errorf("store: qso snapshot: %w", err)
	}
	return nil
}

// InspectQSO checks that the file at path is an intact QSO log (qso.db of a backup) and returns how many QSOs it holds.
func InspectQSO(path string) (int, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?"+url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}.Encode())
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var chk string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&chk); err != nil {
		return 0, fmt.Errorf("not a database: %w", err)
	}
	if chk != "ok" {
		return 0, fmt.Errorf("database is damaged: %s", chk)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type IN ('trigger','view')`).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, errors.New("database contains triggers or views")
	}
	var v int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("not a QSO log: %w", err)
	}
	if v > len(qsoMigrations) {
		return 0, ErrSchemaNewer
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM qsos`).Scan(&n); err != nil {
		return 0, fmt.Errorf("not a QSO log: %w", err)
	}
	return n, nil
}

// MergeQSOFile merges the QSOs of a QSO log file (qso.db of a backup) into the log: what the log has is kept, and contacts it
// has already (qsolog.SameContact) are skipped. The file is only read.
func (s *Store) MergeQSOFile(path string) (MergeResult, error) {
	if _, err := InspectQSO(path); err != nil {
		return MergeResult{}, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?"+url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}.Encode())
	if err != nil {
		return MergeResult{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	qs, err := readQSOs(db)
	if err != nil {
		return MergeResult{}, err
	}
	return s.mergeQSOs(qs, mergeOpts{keepTimes: true})
}
