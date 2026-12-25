package helper

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/w1jar/nodespot/internal/useragent"
)

// First run of an SD card image (docs/IMAGE.md): "nodespot-helper first-run",
// the main process of nodespot-firstrun.service, updates nodespot and then the
// whole system, prepares the Pi for an MMDVM hat, restarts it once if that is
// needed, and only then lets setup open. The web server reads the state file to show it.

const (
	// DefaultFirstRunDir holds what must survive a restart. image.json marks
	// an install made from an image; pending is there until the first run is
	// over.
	DefaultFirstRunDir = "/var/lib/nodespot-firstrun"
	// DefaultFirstRunRunDir holds the live state. It is in RAM: the progress
	// changes every second, which an SD card should not have to store.
	DefaultFirstRunRunDir = "/run/nodespot-firstrun"

	firstRunImageFile   = "image.json"
	firstRunPendingFile = "pending"
	firstRunStateFile   = "state.json"
	firstRunActionFile  = "action"

	// firstRunProbeURL answers when the node is online. It is HTTPS, so a
	// clock that is far off fails here too.
	firstRunProbeURL = "https://w1jar.github.io/nodespot/latest.json"
)

// FirstRunState.State.
const (
	FirstRunRunning    = "running"
	FirstRunOffline    = "offline"
	FirstRunFailed     = "failed"
	FirstRunRestarting = "restarting"
)

// FirstRunState.Step.
const (
	FirstRunStarting = "starting"
	FirstRunNetwork  = "network"
	FirstRunNodespot = "nodespot"
	FirstRunSystem   = "system"
)

// Actions of firstrun-action.
const (
	FirstRunRetry    = "retry"
	FirstRunContinue = "continue"
)

// FirstRunState is what the setup page shows. It is served without a login, so
// it holds no log and no package names.
type FirstRunState struct {
	State string `json:"state"`
	Step  string `json:"step"`
	// Phase is "download" or "install" while apt works, Percent its progress.
	Phase   string `json:"phase,omitempty"`
	Percent *int   `json:"percent,omitempty"`
	// Packages is the number of system packages being updated.
	Packages int    `json:"packages,omitempty"`
	Error    string `json:"error,omitempty"`
}

// firstRunPending is the content of the pending file (empty in a new image).
type firstRunPending struct {
	NodespotDone bool `json:"nodespotDone,omitempty"`
	// RestartBoot is the boot ID in which the final restart was asked for.
	RestartBoot string `json:"restartBoot,omitempty"`
}

// IsImageInstall reports whether this node was installed from an SD card image.
func IsImageInstall(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, firstRunImageFile))
	return err == nil
}

// ReadFirstRun returns the state of the first run, nil when there is none or
// it is over.
func ReadFirstRun(dir, runDir string) *FirstRunState {
	path := filepath.Join(dir, firstRunPendingFile)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	b, _ := os.ReadFile(path)
	st := FirstRunState{State: FirstRunRunning, Step: FirstRunStarting}
	// Around the final restart the live state is gone before the web server is,
	// and back after it.
	var p firstRunPending
	if json.Unmarshal(b, &p) == nil && p.RestartBoot != "" {
		st = FirstRunState{State: FirstRunRestarting, Step: FirstRunSystem}
	}
	if b, err := os.ReadFile(filepath.Join(runDir, firstRunStateFile)); err == nil {
		var v FirstRunState
		if json.Unmarshal(b, &v) == nil && v.State != "" {
			st = v
		}
	}
	return &st
}

// FirstRun does the first run. The zero value of every field but Ops means its
// default; tests replace them.
type FirstRun struct {
	Ops         *Ops
	Dir, RunDir string
	Log         *log.Logger

	// Apt runs one apt or dpkg command and calls status for each line it
	// writes to file descriptor 3.
	Apt func(ctx context.Context, status func(line string), argv ...string) (out string, code int, err error)
	// Online reports whether the update server answers.
	Online func(ctx context.Context) bool
	BootID func() string
	// Reexec replaces the process with the updated helper.
	Reexec func() error
	Sleep  func(ctx context.Context, d time.Duration) error

	st       FirstRunState
	pending  firstRunPending
	lastSave time.Time
}

const (
	firstRunPoll        = 2 * time.Second
	firstRunOfflineTime = 3 * time.Minute // without a network before the page says so
	firstRunClockTime   = 2 * time.Minute // online without a time sync before going on anyway
	firstRunTries       = 3
	firstRunTryPause    = 20 * time.Second
	firstRunLockPause   = 15 * time.Second
	firstRunLockTries   = 60               // 15 minutes
	firstRunCloudWait   = 3 * time.Minute  // before the updates
	firstRunCloudEnd    = 10 * time.Minute // before the restart
	firstRunAptTimeout  = 4 * time.Hour
	firstRunRebootWait  = 5 * time.Minute
)

// errFirstRunSkipped: the user chose to continue without updating.
var errFirstRunSkipped = errors.New("continued without updating")

func (f *FirstRun) defaults() {
	if f.Dir == "" {
		f.Dir = DefaultFirstRunDir
	}
	if f.RunDir == "" {
		f.RunDir = DefaultFirstRunRunDir
	}
	if f.Log == nil {
		f.Log = log.New(os.Stdout, "", 0)
	}
	if f.Apt == nil {
		f.Apt = execApt
	}
	if f.Online == nil {
		f.Online = firstRunOnline
	}
	if f.BootID == nil {
		f.BootID = func() string {
			b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
			return strings.TrimSpace(string(b))
		}
	}
	if f.Reexec == nil {
		// The package was just replaced, so /proc/self/exe is the deleted old
		// file: start the installed path.
		f.Reexec = func() error {
			const self = "/usr/libexec/nodespot/nodespot-helper"
			return syscall.Exec(self, []string{self, "first-run"}, os.Environ())
		}
	}
	if f.Sleep == nil {
		f.Sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
}

// Run does the whole first run. It returns nil when it is over (or was over
// already); after an error systemd starts it again.
func (f *FirstRun) Run(ctx context.Context) error {
	f.defaults()
	b, err := os.ReadFile(filepath.Join(f.Dir, firstRunPendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_ = json.Unmarshal(b, &f.pending) // empty or damaged: from the start
	if err := os.MkdirAll(f.RunDir, 0o755); err != nil {
		return err
	}
	if rb := f.pending.RestartBoot; rb != "" {
		if rb != f.BootID() {
			f.Log.Print("first run: restarted, done")
			return f.finish()
		}
		return f.restart(ctx)
	}

	f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunStarting})
	f.waitCloudInit(ctx, firstRunCloudWait)
	for try := 1; ; {
		err := f.update(ctx)
		switch {
		case err == nil:
			return f.finishOrRestart(ctx)
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errFirstRunSkipped):
			f.Log.Print("first run: ", err)
			return f.finishOrRestart(ctx)
		}
		f.Log.Printf("first run: try %d: %v", try, err)
		if try < firstRunTries {
			try++
			if err := f.Sleep(ctx, firstRunTryPause); err != nil {
				return err
			}
			continue
		}
		f.set(FirstRunState{State: FirstRunFailed, Step: f.st.Step, Error: err.Error()})
		act, err := f.waitAction(ctx)
		if err != nil {
			return err
		}
		if act == FirstRunContinue {
			f.Log.Print("first run: ", errFirstRunSkipped)
			return f.finishOrRestart(ctx)
		}
		try = 1
	}
}

// update brings nodespot and then the system up to date.
func (f *FirstRun) update(ctx context.Context) error {
	if err := f.waitOnline(ctx); err != nil {
		return err
	}
	// A power cut in the middle of an upgrade leaves half-installed packages.
	f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunNodespot})
	if err := f.apt(ctx, "Repairing an interrupted update", "dpkg", "--force-confdef", "--force-confold", "--configure", "-a"); err != nil {
		return err
	}
	if err := f.apt(ctx, "Repairing an interrupted update", aptGet("-f", "install")...); err != nil {
		return err
	}
	if !f.pending.NodespotDone {
		if err := f.updateNodespot(ctx); err != nil {
			return err
		}
	}
	return f.updateSystem(ctx)
}

func (f *FirstRun) updateNodespot(ctx context.Context) error {
	before, err := f.Ops.installed(ctx)
	if err != nil {
		return err
	}
	if err := f.apt(ctx, "Checking for a new nodespot version", "apt-get", "update", "-q",
		"-o", "Dir::Etc::sourcelist=sources.list.d/nodespot.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0",
		"-o", "APT::Update::Error-Mode=any"); err != nil {
		return err
	}
	if err := f.apt(ctx, "Updating nodespot", aptGet("--only-upgrade", "--no-install-recommends", "install", pkgName)...); err != nil {
		return err
	}
	f.pending.NodespotDone = true
	if err := f.savePending(); err != nil {
		return err
	}
	after, err := f.Ops.installed(ctx)
	if err != nil {
		return err
	}
	if after.Installed != before.Installed {
		f.Log.Printf("first run: nodespot %s -> %s", before.Installed, after.Installed)
		// Do the rest with the code of the new version.
		if err := f.Reexec(); err != nil {
			f.Log.Printf("first run: cannot start the new helper, going on with the old one: %v", err)
		}
	}
	return nil
}

func (f *FirstRun) updateSystem(ctx context.Context) error {
	f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunSystem})
	if err := f.apt(ctx, "Checking for system updates", "apt-get", "update", "-q", "-o", "APT::Update::Error-Mode=any"); err != nil {
		return err
	}
	out, code, err := f.Ops.Run.Run(ctx, "env", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive",
		"apt-get", "-q", "-s", "-o", "Debug::NoLocking=1", "full-upgrade")
	if err != nil {
		return err
	}
	if code != 0 {
		return firstRunError("Checking for system updates", out)
	}
	pkgs, _ := ParseUpgradeSim(out)
	if len(pkgs) == 0 {
		return nil
	}
	f.Log.Printf("first run: %d system packages to update", len(pkgs))
	f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunSystem, Packages: len(pkgs)})
	// Before the upgrade: after a power cut the rest may need no restart, but
	// what was installed before it does.
	if needsRestart(pkgs) {
		if err := f.mark("restart"); err != nil {
			return err
		}
	}
	return f.apt(ctx, "Updating the system", aptGet("full-upgrade")...)
}

// aptGet is an apt-get command line that asks nothing and keeps changed
// configuration files.
func aptGet(args ...string) []string {
	return append([]string{"apt-get", "-y", "-q", "-o", "DPkg::Lock::Timeout=600", "-o", "APT::Status-Fd=3",
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "-o", "Dpkg::Use-Pty=0"}, args...)
}

// apt runs one command, shows its progress and waits for another apt to
// finish.
func (f *FirstRun) apt(ctx context.Context, what string, argv ...string) error {
	actx, cancel := context.WithTimeout(ctx, firstRunAptTimeout)
	defer cancel()
	for try := 1; ; try++ {
		out, code, err := f.Apt(actx, f.progress, argv...)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		if code == 0 {
			return nil
		}
		if !aptLockRe.MatchString(out) || try >= firstRunLockTries {
			f.Log.Print(LastLines(out, 15))
			return firstRunError(what, out)
		}
		if err := f.Sleep(actx, firstRunLockPause); err != nil {
			return err
		}
	}
}

// firstRunError is a short error for the page: apt's first error line.
func firstRunError(what, out string) error {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if m, ok := strings.CutPrefix(l, "E: "); ok {
			if r := []rune(m); len(r) > 200 {
				m = string(r[:200]) + "..."
			}
			return fmt.Errorf("%s failed: %s", what, m)
		}
	}
	return fmt.Errorf("%s failed", what)
}

// progress reads one APT::Status-Fd line, "dlstatus:..." (download) or
// "pmstatus:..." (install). The percentage is the first number after the
// package, whose name may hold a colon ("libc6:arm64").
func (f *FirstRun) progress(line string) {
	kind, rest, _ := strings.Cut(line, ":")
	phase := map[string]string{"dlstatus": "download", "pmstatus": "install"}[kind]
	if phase == "" {
		return
	}
	for i, p := range strings.Split(rest, ":") {
		if i == 0 {
			continue
		}
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			continue
		}
		n := min(max(int(v), 0), 100)
		if f.st.Phase == phase && f.st.Percent != nil && *f.st.Percent == n {
			return
		}
		same := f.st.Phase == phase
		f.st.Phase, f.st.Percent = phase, &n
		if !same || f.Ops.now().Sub(f.lastSave) >= time.Second {
			f.saveState()
		}
		return
	}
}

// waitOnline waits for the update server and a correct clock: a Pi has no
// battery clock, and apt refuses signatures from the future.
func (f *FirstRun) waitOnline(ctx context.Context) error {
	f.clearAction()
	f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunNetwork})
	var waited, online time.Duration
	for {
		start := f.Ops.now()
		up := f.Online(ctx)
		took := f.Ops.now().Sub(start) + firstRunPoll // without an answer a try takes a while itself
		if up {
			if f.clockSynced(ctx) || online >= firstRunClockTime {
				return nil
			}
			if f.st.State == FirstRunOffline {
				f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunNetwork})
			}
			online += took
		} else {
			online = 0
		}
		if f.takeAction() == FirstRunContinue {
			return errFirstRunSkipped
		}
		if err := f.Sleep(ctx, firstRunPoll); err != nil {
			return err
		}
		waited += took
		if online == 0 && waited >= firstRunOfflineTime && f.st.State != FirstRunOffline {
			f.set(FirstRunState{State: FirstRunOffline, Step: FirstRunNetwork})
		}
	}
}

func (f *FirstRun) clockSynced(ctx context.Context) bool {
	out, code, err := f.Ops.Run.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	return err == nil && code == 0 && strings.TrimSpace(out) == "yes"
}

// waitCloudInit lets cloud-init finish what was set in Raspberry Pi Imager
// (user, WiFi). Its last unit runs after multi-user.target, so this unit cannot
// be ordered after it. Without internet that unit tries its own apt-get update
// for minutes, so the updates do not wait for its end (apt has its lock); the
// restart does.
func (f *FirstRun) waitCloudInit(ctx context.Context, limit time.Duration) {
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if _, code, err := f.Ops.Run.Run(cctx, "cloud-init", "status", "--wait"); err != nil || code != 0 {
		f.Log.Printf("first run: cloud-init status: exit %d, %v (going on)", code, err)
	}
}

// restartPkgs are the packages whose update only takes effect after a restart.
// Raspberry Pi OS does not write /run/reboot-required for its kernels.
var restartPkgs = regexp.MustCompile(`^(linux-image-.*|raspi-firmware|firmware-.*|rpi-eeprom|libc6|libssl3.*|systemd|udev|dbus.*|wpasupplicant|network-manager|initramfs-tools.*)$`)

func needsRestart(pkgs []OSPackage) bool {
	for _, p := range pkgs {
		if name, _, _ := strings.Cut(p.Name, ":"); restartPkgs.MatchString(name) {
			return true
		}
	}
	return false
}

// preparePi reports whether a restart is needed. A failure is only logged: the
// buttons in the settings are still there.
func (f *FirstRun) preparePi(ctx context.Context) (restart bool) {
	if _, pi := f.Ops.piModel(); !pi {
		return false
	}
	changes, restart, err := f.Ops.PreparePi(ctx)
	for _, c := range changes {
		f.Log.Print("first run: ", c)
	}
	if err != nil {
		f.Log.Print("first run: ", err)
	}
	return restart
}

func (f *FirstRun) finishOrRestart(ctx context.Context) error {
	if f.st.State != FirstRunRunning { // it waited for an answer, which was "continue"
		f.set(FirstRunState{State: FirstRunRunning, Step: FirstRunStarting})
	}
	f.waitCloudInit(ctx, firstRunCloudEnd)
	need, _ := ReadReboot(f.Ops.rebootFiles())
	if f.preparePi(ctx) {
		need = true
	}
	if _, err := os.Stat(filepath.Join(f.Dir, "restart")); err == nil {
		need = true
	}
	if !need {
		f.Log.Print("first run: done, no restart needed")
		return f.finish()
	}
	f.pending.RestartBoot = f.BootID()
	if err := f.savePending(); err != nil {
		return err
	}
	return f.restart(ctx)
}

// restart restarts the Pi; the next start finds RestartBoot and finishes.
func (f *FirstRun) restart(ctx context.Context) error {
	f.Log.Print("first run: restarting the Pi")
	f.set(FirstRunState{State: FirstRunRestarting, Step: FirstRunSystem})
	if err := f.Sleep(ctx, 2*firstRunPoll); err != nil { // the page polls: let it see this
		return err
	}
	out, code, err := f.Ops.Run.Run(ctx, "systemctl", "--no-block", "reboot")
	if err == nil && code == 0 {
		if err := f.Sleep(ctx, firstRunRebootWait); err != nil {
			return err
		}
	}
	// Still here: setup must not stay closed because of it.
	f.Log.Printf("first run: the restart did not happen: %s %v", LastLines(out, 3), err)
	return f.finish()
}

func (f *FirstRun) finish() error {
	_ = os.Remove(filepath.Join(f.Dir, "restart"))
	if err := os.Remove(filepath.Join(f.Dir, firstRunPendingFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Join(f.RunDir, firstRunStateFile))
	return nil
}

func (f *FirstRun) mark(name string) error { return writeAtomic(filepath.Join(f.Dir, name), nil) }

func (f *FirstRun) savePending() error {
	b, err := json.Marshal(f.pending)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(f.Dir, firstRunPendingFile), b)
}

func (f *FirstRun) set(st FirstRunState) {
	// The new helper starts over after the nodespot update: the page must not
	// go back to an earlier step for the seconds this takes.
	if f.pending.NodespotDone && st.State == FirstRunRunning {
		st.Step = FirstRunSystem
	}
	f.st = st
	f.saveState()
}

func (f *FirstRun) saveState() {
	f.lastSave = f.Ops.now()
	b, err := json.Marshal(f.st)
	if err == nil {
		err = writeAtomic(filepath.Join(f.RunDir, firstRunStateFile), b)
	}
	if err != nil {
		f.Log.Printf("first run: cannot save the state: %v", err)
	}
}

func (f *FirstRun) actionPath() string { return filepath.Join(f.RunDir, firstRunActionFile) }
func (f *FirstRun) clearAction()       { _ = os.Remove(f.actionPath()) }

func (f *FirstRun) takeAction() string {
	b, err := os.ReadFile(f.actionPath())
	if err != nil {
		return ""
	}
	f.clearAction()
	return strings.TrimSpace(string(b))
}

func (f *FirstRun) waitAction(ctx context.Context) (string, error) {
	f.clearAction()
	for {
		if a := f.takeAction(); a == FirstRunRetry || a == FirstRunContinue {
			return a, nil
		}
		if err := f.Sleep(ctx, firstRunPoll); err != nil {
			return "", err
		}
	}
}

func firstRunOnline(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, firstRunProbeURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", useragent.String())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	return res.StatusCode == http.StatusOK
}

// aptOutMax bounds what is kept of apt's output (the end of it).
const aptOutMax = 256 << 10

// aptWaitDelay is how long a stopped dpkg may take, and how long a finished one
// is waited for when something still holds its output.
var aptWaitDelay = time.Minute

type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2*aptOutMax {
		t.b = append([]byte(nil), t.b[len(t.b)-aptOutMax:]...)
	}
	return len(p), nil
}

// execApt runs argv with file descriptor 3 connected to status.
func execApt(ctx context.Context, status func(string), argv ...string) (string, int, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return "", -1, err
	}
	defer r.Close()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	// SIGTERM, not SIGKILL: dpkg finishes the package it is at.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = aptWaitDelay
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive", "APT_LISTCHANGES_FRONTEND=none")
	cmd.ExtraFiles = []*os.File{w}
	var out tailBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		w.Close()
		return "", -1, err
	}
	w.Close()
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			status(sc.Text())
		}
		_, _ = io.Copy(io.Discard, r)
	}()
	err = cmd.Wait()
	// A service started by a package may still hold the pipe: do not wait for it.
	_ = r.SetReadDeadline(time.Now().Add(time.Second))
	<-read
	text := string(bytes.ToValidUTF8(out.b, nil))
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return text, ee.ExitCode(), nil
	}
	// ErrWaitDelay: the command is done, but something it started still holds
	// its output.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", -1, err
	}
	return text, 0, nil
}
