package helper

import (
	"context"
	"errors"
	"path/filepath"
)

// Ops of an install made from an SD card image (firstrun.go, docs/IMAGE.md).
const (
	// OpFirstRunAction answers a first run that waits: SysRequest.FirstRun is
	// FirstRunRetry or FirstRunContinue.
	OpFirstRunAction = "firstrun-action"
)

func init() {
	registerSysOp(OpFirstRunAction, func(o *Ops, _ context.Context, r *SysRequest) (any, error) {
		return OKResult{OK: true}, o.FirstRunAction(r.FirstRun)
	})
}

// FirstRunPaths holds the directories of the first run; the zero value means
// the defaults.
type FirstRunPaths struct{ Dir, RunDir string }

func (o *Ops) firstRunDirs() (dir, runDir string) {
	dir, runDir = o.FirstRun.Dir, o.FirstRun.RunDir
	if dir == "" {
		dir = DefaultFirstRunDir
	}
	if runDir == "" {
		runDir = DefaultFirstRunRunDir
	}
	return dir, runDir
}

// FirstRunAction passes the user's choice to the waiting first run.
func (o *Ops) FirstRunAction(action string) error {
	if action != FirstRunRetry && action != FirstRunContinue {
		return errors.New("invalid action")
	}
	dir, runDir := o.firstRunDirs()
	st := ReadFirstRun(dir, runDir)
	if st == nil || st.State != FirstRunOffline && st.State != FirstRunFailed {
		return ErrBusy
	}
	return writeAtomic(filepath.Join(runDir, firstRunActionFile), []byte(action+"\n"))
}

// FirstRunAction calls firstrun-action.
func (c *Client) FirstRunAction(ctx context.Context, action string) error {
	var v OKResult
	return c.sys(ctx, OpFirstRunAction, &SysRequest{FirstRun: action}, &v, 1<<20)
}
