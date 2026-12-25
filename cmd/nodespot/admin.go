package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/config"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/store"
)

// Exit codes of "nodespot admin".
const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitLinux    = 3 // "list --quiet" only: Linux users sign in
	exitNobody   = 4 // "list --quiet" only: nobody can sign in yet
	defaultAdmin = "admin"
)

const adminUsage = `Usage: nodespot admin <command> [options]

Manage who signs in to nodespot. Sign-in is with a Linux user of this computer
who may use sudo, never root. A node may have its own account instead, as those
set up before 1.8.10 do. Safe while the service is running. Run as root (sudo).

Commands:
  list [--quiet]
        Show who can sign in. With --quiet print nothing and exit 0 when the
        node has its own account, 3 when Linux users sign in, and 4 when that
        is nobody yet, for scripts.
  create [--username NAME]
        Give the node its own account, for a computer without a suitable Linux
        user. Prompts for the username (default "admin") and, twice and without
        echo, for the password. Linux users can no longer sign in then. Fails
        when there is an account already.
  reset-password USER
        Set a new password for the node's own account and sign it out
        everywhere. For a Linux user, use: sudo passwd USER
  use-linux
        Delete the node's own account: Linux users sign in from now on. Fails
        when no Linux user could.

Options (all commands):
  --config PATH   configuration file (default ` + config.DefaultConfigPath + `)

Input: on a terminal the prompts are interactive. When standard input is not a
terminal (scripting) the password and its confirmation are read as two lines
from standard input, and the username is --username or "admin".

Exit codes: 0 ok, 1 error, 2 usage; "list --quiet" also 3 and 4 (see above).
`

// adminEnv bundles the process-level inputs so tests can drive runAdmin.
type adminEnv struct {
	in     io.Reader
	out    io.Writer
	errw   io.Writer
	isTerm func() bool // is stdin an interactive terminal?
	fd     int         // descriptor for term.ReadPassword
	// linuxUsers lists the Linux users who can sign in (needs root).
	linuxUsers func() ([]string, error)
}

func adminMain(args []string) int {
	return runAdmin(args, adminEnv{
		in: os.Stdin, out: os.Stdout, errw: os.Stderr,
		isTerm: func() bool { return term.IsTerminal(int(os.Stdin.Fd())) },
		fd:     int(os.Stdin.Fd()),
		linuxUsers: func() ([]string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return helper.LoginUsers(ctx, helper.ExecRunner{}, "")
		},
	})
}

func runAdmin(args []string, env adminEnv) int {
	if len(args) == 0 {
		fmt.Fprint(env.errw, adminUsage)
		return exitUsage
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(env.out, adminUsage)
		return exitOK
	case "create", "reset-password", "list", "use-linux":
	case "setup-code":
		fmt.Fprintln(env.errw, "nodespot admin: there is no setup code any more. Open the web page and sign in with your Linux user name and password, not root.")
		return exitError
	default:
		fmt.Fprintf(env.errw, "nodespot admin: unknown command %q\n\n%s", cmd, adminUsage)
		return exitUsage
	}

	fs := flag.NewFlagSet("nodespot admin "+cmd, flag.ContinueOnError)
	fs.SetOutput(env.errw)
	fs.Usage = func() { fmt.Fprint(env.errw, adminUsage) }
	cfgPath := fs.String("config", config.DefaultConfigPath, "path to nodespot.conf")
	var username string
	var quiet bool
	switch cmd {
	case "create":
		fs.StringVar(&username, "username", "", "account name (default: prompt, \"admin\")")
	case "list":
		fs.BoolVar(&quiet, "quiet", false, "print nothing; the exit code says who signs in")
		fs.BoolVar(&quiet, "q", false, "same as --quiet")
	}
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(env.out, adminUsage)
			return exitOK
		}
		return exitUsage
	}
	switch cmd {
	case "reset-password":
		if len(pos) != 1 {
			fmt.Fprint(env.errw, "nodespot admin reset-password: expected exactly one USER\n\n"+adminUsage)
			return exitUsage
		}
	default:
		if len(pos) != 0 {
			fmt.Fprintf(env.errw, "nodespot admin %s: unexpected argument %q\n\n%s", cmd, pos[0], adminUsage)
			return exitUsage
		}
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(env.errw, "nodespot admin: %v\n", err)
		return exitError
	}
	st, done, err := openAdminStore(cfg.DataDir)
	if err != nil {
		fmt.Fprintf(env.errw, "nodespot admin: %v\n", err)
		return exitError
	}
	defer done()

	var rerr error
	code := exitOK
	switch cmd {
	case "create":
		rerr = adminCreate(st, username, env)
	case "reset-password":
		rerr = adminResetPassword(st, pos[0], env)
	case "list":
		code, rerr = adminList(st, quiet, env)
	case "use-linux":
		rerr = adminUseLinux(st, env)
	}
	if rerr != nil {
		fmt.Fprintf(env.errw, "nodespot admin %s: %v\n", cmd, rerr)
		return exitError
	}
	return code
}

// parseInterspersed parses flags that may appear before or after positionals.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

var adminDBNames = []string{"nodespot.db", "nodespot.db-wal", "nodespot.db-shm"}

// openAdminStore opens the store in dir. The returned func closes it and, when
// running as root on a directory owned by someone else (the service user),
// hands the database files back to that owner so the service can still write.
func openAdminStore(dir string) (*store.Store, func(), error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("data directory %s: %v (is nodespot installed? check --config)", dir, errors.Unwrap(err))
	}
	if !fi.IsDir() {
		return nil, nil, fmt.Errorf("data directory %s is not a directory", dir)
	}
	dbPath := filepath.Join(dir, "nodespot.db")
	if syscall.Access(dir, 2) != nil {
		return nil, nil, fmt.Errorf("cannot write to %s: run as root (sudo nodespot admin ...) or as the service user", dir)
	}
	if f, err := os.OpenFile(dbPath, os.O_RDWR, 0); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("cannot write to %s: run as root (sudo nodespot admin ...) or as the service user", dbPath)
		}
	} else {
		f.Close()
	}
	st, err := store.OpenMain(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	done := func() {
		_ = st.Close()
		fixOwnership(dir)
	}
	return st, done, nil
}

func fixOwnership(dir string) {
	if os.Geteuid() != 0 {
		return
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	for _, n := range adminDBNames {
		p := filepath.Join(dir, n)
		pfi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if psys, ok := pfi.Sys().(*syscall.Stat_t); ok && (psys.Uid != sys.Uid || psys.Gid != sys.Gid) {
			_ = os.Lchown(p, int(sys.Uid), int(sys.Gid))
		}
	}
}

// reader serves prompts either interactively or from stdin lines.
type reader struct {
	env  adminEnv
	term bool
	br   *bufio.Reader
}

func newReader(env adminEnv) *reader {
	return &reader{env: env, term: env.isTerm != nil && env.isTerm(), br: bufio.NewReader(env.in)}
}

func (r *reader) line() (string, error) {
	s, err := r.br.ReadString('\n')
	if err != nil && (err != io.EOF || s == "") {
		if err == io.EOF {
			return "", errors.New("unexpected end of input")
		}
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// password asks for a new password twice and validates it.
func (r *reader) password() (string, error) {
	var a, b string
	if r.term {
		var err error
		for i, p := range []*string{&a, &b} {
			prompt := "Password: "
			if i == 1 {
				prompt = "Confirm password: "
			}
			fmt.Fprint(r.env.out, prompt)
			var raw []byte
			raw, err = term.ReadPassword(r.env.fd)
			fmt.Fprintln(r.env.out)
			if err != nil {
				return "", err
			}
			*p = string(raw)
		}
	} else {
		var err error
		if a, err = r.line(); err != nil {
			return "", fmt.Errorf("reading password: %w", err)
		}
		if b, err = r.line(); err != nil {
			return "", fmt.Errorf("reading password confirmation: %w", err)
		}
	}
	if a != b {
		return "", errors.New("passwords do not match")
	}
	if err := auth.ValidatePassword(a); err != nil {
		return "", err
	}
	return a, nil
}

func adminCreate(st *store.Store, username string, env adminEnv) error {
	if own, err := st.HasOwnAccount(); err != nil {
		return err
	} else if own {
		return errors.New("an account exists already (a node has one account); to change its password use: nodespot admin reset-password <user>")
	}
	r := newReader(env)
	if username == "" {
		username = defaultAdmin
		if r.term {
			fmt.Fprintf(env.out, "Username [%s]: ", defaultAdmin)
			s, err := r.line()
			if err != nil {
				return err
			}
			if s = strings.TrimSpace(s); s != "" {
				username = s
			}
		}
	}
	username = strings.TrimSpace(username)
	if err := auth.ValidateUsername(username); err != nil {
		return err
	}
	pw, err := r.password()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if _, err := st.CreateUser(username, hash); err != nil {
		if errors.Is(err, store.ErrExists) {
			return errors.New("an account exists already (a node has one account)")
		}
		return err
	}
	fmt.Fprintf(env.out, "Created account %q. It is the only one that can sign in now.\n", username)
	return nil
}

func adminResetPassword(st *store.Store, username string, env adminEnv) error {
	if own, err := st.HasOwnAccount(); err != nil {
		return err
	} else if !own {
		return fmt.Errorf("this node has no account of its own; Linux users sign in. Change the Linux password with: sudo passwd %s", username)
	}
	u, err := st.UserByName(strings.TrimSpace(username))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no such user %q (see: nodespot admin list)", username)
	} else if err != nil {
		return err
	}
	pw, err := newReader(env).password()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := st.UpdateUserPassword(u.ID, hash); err != nil {
		return err
	}
	if err := st.DeleteUserSessions(u.ID, ""); err != nil {
		return err
	}
	fmt.Fprintf(env.out, "Password for %q changed; all of its sessions were signed out.\n", u.Username)
	return nil
}

func adminList(st *store.Store, quiet bool, env adminEnv) (int, error) {
	own, err := st.HasOwnAccount()
	if err != nil {
		return exitError, err
	}
	if !own {
		return adminListLinux(quiet, env)
	}
	if quiet {
		return exitOK, nil
	}
	users, err := st.ListUsers()
	if err != nil {
		return exitError, err
	}
	tw := tabwriter.NewWriter(env.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "USERNAME\tCREATED")
	for _, u := range users {
		fmt.Fprintf(tw, "%s\t%s\n", u.Username, u.Created.Local().Format("2006-01-02 15:04"))
	}
	return exitOK, tw.Flush()
}

// adminListLinux shows the Linux users who can sign in, or how to get one.
func adminListLinux(quiet bool, env adminEnv) (int, error) {
	users, err := env.linuxUsers()
	if quiet {
		if err == nil && len(users) == 0 {
			return exitNobody, nil
		}
		return exitLinux, nil
	}
	if err == nil && len(users) == 0 {
		fmt.Fprint(env.out, `Nobody can sign in yet: that takes a Linux user with a password who may use sudo.
Add one:                             sudo adduser NAME && sudo usermod -aG sudo NAME
Or set a password for your user:     sudo passwd NAME
Or give nodespot its own account:    sudo nodespot admin create
`)
		return exitOK, nil
	}
	fmt.Fprintln(env.out, "Sign in with your Linux user name and password, not root.")
	if err != nil {
		fmt.Fprintln(env.out, "Run this as root (sudo) to see which users can sign in.")
	} else {
		fmt.Fprintf(env.out, "Users who can sign in: %s\n", strings.Join(users, ", "))
	}
	return exitOK, nil
}

// adminUseLinux deletes the own account, but only when that locks nobody out.
func adminUseLinux(st *store.Store, env adminEnv) error {
	own, err := st.HasOwnAccount()
	if err != nil {
		return err
	}
	if own {
		users, err := env.linuxUsers()
		if err != nil {
			return fmt.Errorf("cannot list the Linux users (run as root): %w", err)
		}
		if len(users) == 0 {
			return errors.New("no Linux user could sign in: that takes a user with a password who may use sudo. The account stays")
		}
		if err := st.RemoveOwnAccount(); err != nil {
			return err
		}
		fmt.Fprintln(env.out, "nodespot's own account is deleted.")
	}
	_, err = adminListLinux(false, env)
	return err
}
