package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Ops of an install made from an SD card image (firstrun.go, docs/IMAGE.md).
const (
	// OpFirstRunAction answers a first run that waits: SysRequest.FirstRun is
	// FirstRunRetry or FirstRunContinue.
	OpFirstRunAction = "firstrun-action"
	// OpSystemLogin checks the Linux user name and password set in Raspberry
	// Pi Imager, which unlock setup in place of the setup code.
	OpSystemLogin = "system-login"
)

func init() {
	registerSysOp(OpFirstRunAction, func(o *Ops, _ context.Context, r *SysRequest) (any, error) {
		return OKResult{OK: true}, o.FirstRunAction(r.FirstRun)
	})
	registerSysOp(OpSystemLogin, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		ok, err := o.SystemLogin(ctx, r.LoginUser, r.LoginPassword)
		return OKResult{OK: ok}, err
	})
}

// FirstRunPaths holds the directories of the first run and the password check;
// the zero value means the defaults.
type FirstRunPaths struct {
	Dir, RunDir string
	// CheckPassword reports whether password is the Linux password of user.
	CheckPassword func(ctx context.Context, user, password string) (bool, error)
	FailDelay     time.Duration // default 2 s

	loginMu sync.Mutex
}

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

var linuxUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// SystemLogin reports whether user and password are those of a Linux account
// that may use sudo: who has that could also run "sudo nodespot admin create".
// It works on installs made from an image only.
func (o *Ops) SystemLogin(ctx context.Context, user, password string) (bool, error) {
	if dir, _ := o.firstRunDirs(); !IsImageInstall(dir) {
		return false, errors.New("not installed from an image")
	}
	// One at a time and slow after a miss, whatever the web server allows.
	o.FirstRun.loginMu.Lock()
	defer o.FirstRun.loginMu.Unlock()
	ok, err := o.systemLogin(ctx, user, password)
	if err == nil && !ok {
		d := o.FirstRun.FailDelay
		if d == 0 {
			d = 2 * time.Second
		}
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
	}
	return ok, err
}

func (o *Ops) systemLogin(ctx context.Context, user, password string) (bool, error) {
	if !linuxUserRe.MatchString(user) || password == "" || len(password) > 512 || strings.ContainsAny(password, "\x00\r\n") {
		return false, nil
	}
	out, code, err := o.Run.Run(ctx, "id", "-u", "--", user)
	if err != nil {
		return false, fmt.Errorf("id: %w", err)
	}
	uid, cerr := strconv.Atoi(strings.TrimSpace(out))
	if code != 0 || cerr != nil || uid < 1000 || uid >= 65534 {
		return false, nil
	}
	out, code, err = o.Run.Run(ctx, "id", "-nG", "--", user)
	if err != nil {
		return false, fmt.Errorf("id: %w", err)
	}
	admin := false
	for _, g := range strings.Fields(out) {
		admin = admin || g == "sudo"
	}
	if code != 0 || !admin {
		return false, nil
	}
	check := o.FirstRun.CheckPassword
	if check == nil {
		check = unixCheckPassword
	}
	return check(ctx, user, password)
}

// unixCheckPassword asks unix_chkpwd, PAM's own password checker (package
// libpam-modules-bin, on every Debian): it reads the shadow file and knows
// every hash the system uses. The password goes in on stdin, NUL-terminated.
func unixCheckPassword(ctx context.Context, user, password string) (bool, error) {
	cmd := exec.CommandContext(ctx, "/usr/sbin/unix_chkpwd", user, "nonull")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdin = strings.NewReader(password + "\x00")
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return false, nil
	}
	return err == nil, err
}

// FirstRunAction calls firstrun-action.
func (c *Client) FirstRunAction(ctx context.Context, action string) error {
	var v OKResult
	return c.sys(ctx, OpFirstRunAction, &SysRequest{FirstRun: action}, &v, 1<<20)
}

// SystemLogin calls system-login.
func (c *Client) SystemLogin(ctx context.Context, user, password string) (bool, error) {
	var v OKResult
	err := c.sys(ctx, OpSystemLogin, &SysRequest{LoginUser: user, LoginPassword: password}, &v, 1<<20)
	return v.OK, err
}
