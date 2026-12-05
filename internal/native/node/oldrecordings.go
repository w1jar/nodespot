package node

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// oldRecordingsDir is the folder under Options.StateDir where an earlier
// build kept the call recordings of the level review (since removed).
const oldRecordingsDir = "levelreview"

// cleanOldRecordings deletes the recordings folder of the removed level
// review under stateDir, once at node start, and logs one Info line with what
// it freed. A folder that does not exist (the usual case) is not an error and
// logs nothing; so is an empty stateDir.
func cleanOldRecordings(stateDir string, log *slog.Logger) {
	if stateDir == "" {
		return
	}
	dir := filepath.Join(stateDir, oldRecordingsDir)
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		log.Warn("old call recordings: not deleted", "dir", dir, "err", err)
		return
	}
	if !fi.IsDir() {
		return // not ours: leave it alone
	}
	var files int
	var bytes int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("old call recordings: not deleted", "dir", dir, "err", err)
		return
	}
	log.Info("deleted the old call recordings of the removed level review", "dir", dir, "files", files, "freedBytes", bytes)
}
