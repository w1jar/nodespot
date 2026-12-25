package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sign-in with a Linux user of this computer. nodespot itself runs without
// privileges and cannot read the shadow file, so the helper checks and changes
// the password. Only users who may use sudo count: they control the computer
// anyway. Root never does.
const (
	OpSystemLogin    = "system-login"
	OpSystemPassword = "system-password"
	// OpSystemLoginAny reports whether any Linux user could sign in.
	OpSystemLoginAny = "system-login-any"
)

func init() {
	registerSysOp(OpSystemLogin, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		ok, err := o.SystemLogin(ctx, r.LoginUser, r.LoginPassword)
		return OKResult{OK: ok}, err
	})
	registerSysOp(OpSystemPassword, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		ok, err := o.SystemPassword(ctx, r.LoginUser, r.LoginPassword, r.NewPassword)
		return OKResult{OK: ok}, err
	})
	registerSysOp(OpSystemLoginAny, func(o *Ops, ctx context.Context, _ *SysRequest) (any, error) {
		users, err := LoginUsers(ctx, o.Run, "")
		return OKResult{OK: len(users) > 0}, err
	})
}

// LinuxLogin holds the injectable parts; the zero value means the real ones.
type LinuxLogin struct {
	// Check reports whether password is the Linux password of user.
	Check func(ctx context.Context, user, password string) (bool, error)
	// Set changes the Linux password of user; false when the system refuses it.
	Set       func(ctx context.Context, user, password string) (bool, error)
	FailDelay time.Duration // default 2 s

	mu sync.Mutex
}

var linuxUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)

// sudoAllRe matches the line of "sudo -l" that allows every command as root.
var sudoAllRe = regexp.MustCompile(`(?m)^\s+\((ALL|root)(\s*:[^),]*)?\)\s*([A-Z_]+:\s*)*ALL\s*$`)

func linuxPasswordOK(p string) bool {
	return p != "" && len(p) <= 512 && !strings.ContainsAny(p, "\x00\r\n")
}

// SystemLogin reports whether user and password are those of a Linux user who
// may use sudo. A miss takes a while to answer.
func (o *Ops) SystemLogin(ctx context.Context, user, password string) (bool, error) {
	start := time.Now()
	ok, err := o.systemLogin(ctx, user, password)
	if err == nil && !ok {
		d := o.Linux.FailDelay
		if d == 0 {
			d = 2 * time.Second
		}
		select {
		case <-time.After(d - time.Since(start)):
		case <-ctx.Done():
		}
	}
	return ok, err
}

func (o *Ops) systemLogin(ctx context.Context, user, password string) (bool, error) {
	if !linuxUserRe.MatchString(user) || !linuxPasswordOK(password) {
		return false, nil
	}
	if ok, err := linuxAdmin(ctx, o.Run, user); err != nil || !ok {
		return false, err
	}
	check := o.Linux.Check
	if check == nil {
		check = unixCheckPassword
	}
	// One at a time: a check takes a good part of a second of a Pi's CPU.
	o.Linux.mu.Lock()
	defer o.Linux.mu.Unlock()
	return check(ctx, user, password)
}

// SystemPassword changes the Linux password of user, who must be able to sign
// in with current. It is false when current is wrong or the system refuses the
// new password.
func (o *Ops) SystemPassword(ctx context.Context, user, current, password string) (bool, error) {
	if !linuxPasswordOK(password) {
		return false, nil
	}
	if ok, err := o.SystemLogin(ctx, user, current); err != nil || !ok {
		return false, err
	}
	set := o.Linux.Set
	if set == nil {
		set = chpasswd
	}
	return set(ctx, user, password)
}

// linuxAdmin reports whether user is a regular Linux user who may use sudo.
func linuxAdmin(ctx context.Context, run Runner, user string) (bool, error) {
	out, code, err := run.Run(ctx, "id", "-u", "--", user)
	if err != nil {
		return false, fmt.Errorf("id: %w", err)
	}
	uid, cerr := strconv.Atoi(strings.TrimSpace(out))
	if code != 0 || cerr != nil || uid < 1000 || uid >= 65534 {
		return false, nil
	}
	out, code, err = run.Run(ctx, "id", "-nG", "--", user)
	if err != nil {
		return false, fmt.Errorf("id: %w", err)
	}
	if code == 0 {
		for _, g := range strings.Fields(out) {
			if g == "sudo" {
				return true, nil
			}
		}
	}
	// Some systems name the user in /etc/sudoers.d instead. No sudo, no admin.
	out, code, err = run.Run(ctx, "sudo", "-n", "-l", "-U", user)
	return err == nil && code == 0 && sudoAllRe.MatchString(out), nil
}

// unixCheckPassword asks unix_chkpwd, PAM's own password checker (package
// libpam-modules-bin, on every Debian): it reads the shadow file and knows
// every hash the system uses. The password goes in on stdin, NUL-terminated.
func unixCheckPassword(ctx context.Context, user, password string) (bool, error) {
	for _, mode := range []string{"nonull", "chkexpiry"} {
		cmd := exec.CommandContext(ctx, "/usr/sbin/unix_chkpwd", user, mode)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		cmd.Stdin = strings.NewReader(password + "\x00")
		err := cmd.Run()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if mode == "chkexpiry" && ee.ExitCode() != pamAcctExpired {
				continue // a password that is due for a change still signs in
			}
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

const pamAcctExpired = 13

// chpasswd sets a password the way "passwd" does for root. The input is one
// "user:password" line; linuxPasswordOK keeps line breaks out of it.
func chpasswd(ctx context.Context, user, password string) (bool, error) {
	cmd := exec.CommandContext(ctx, "/usr/sbin/chpasswd")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdin = strings.NewReader(user + ":" + password + "\n")
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return false, nil
	}
	return err == nil, err
}

// LoginUsers lists the Linux users who can sign in: they may use sudo and have
// a password. It must run as root; shadow is the shadow file ("" = the real one).
func LoginUsers(ctx context.Context, run Runner, shadow string) ([]string, error) {
	if shadow == "" {
		shadow = "/etc/shadow"
	}
	f, err := os.Open(shadow)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), ":")
		// "!" or "*" in front: the password is locked, or there is none.
		if len(p) < 2 || p[1] == "" || strings.ContainsAny(p[1][:1], "!*") || !linuxUserRe.MatchString(p[0]) {
			continue
		}
		ok, err := linuxAdmin(ctx, run, p[0])
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p[0])
		}
	}
	return out, sc.Err()
}

// SystemLogin calls system-login.
func (c *Client) SystemLogin(ctx context.Context, user, password string) (bool, error) {
	var v OKResult
	err := c.sys(ctx, OpSystemLogin, &SysRequest{LoginUser: user, LoginPassword: password}, &v, 1<<20)
	return v.OK, err
}

// SystemPassword calls system-password.
func (c *Client) SystemPassword(ctx context.Context, user, current, password string) (bool, error) {
	var v OKResult
	err := c.sys(ctx, OpSystemPassword, &SysRequest{LoginUser: user, LoginPassword: current, NewPassword: password}, &v, 1<<20)
	return v.OK, err
}

// SystemLoginAny calls system-login-any.
func (c *Client) SystemLoginAny(ctx context.Context) (bool, error) {
	var v OKResult
	err := c.sys(ctx, OpSystemLoginAny, nil, &v, 1<<20)
	return v.OK, err
}
