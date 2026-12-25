package helper

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const simNothing = "Reading package lists...\n0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"

// frEnv is a first run on temporary directories with a fake apt and clock.
type frEnv struct {
	*FirstRun
	t      *testing.T
	run    *fakeRunner
	apt    []string          // the apt and dpkg commands, in order
	fail   map[string]string // substring of a command -> its output (exit 100)
	online bool
	slept  time.Duration
	states []FirstRunState           // the state at each sleep
	onWait func(slept time.Duration) // called at each sleep
}

func newFirstRunEnv(t *testing.T, sim string) *frEnv {
	t.Helper()
	dir := t.TempDir()
	e := &frEnv{t: t, online: true, fail: map[string]string{}}
	e.run = &fakeRunner{rules: map[string]resp{
		"cloud-init status --wait": {},
		"timedatectl show":         {out: "yes\n"},
		"dpkg-query":               {out: "1.8.10"},
		"env LC_ALL=C DEBIAN_FRONTEND=noninteractive apt-get -q -s": {out: sim},
		"systemctl --no-block reboot":                               {},
	}}
	ops := &Ops{Run: e.run, RebootFile: filepath.Join(dir, "reboot-required"), RebootPkgsFile: filepath.Join(dir, "pkgs"),
		RF: RFPaths{Model: filepath.Join(dir, "no-pi")}}
	e.FirstRun = &FirstRun{Ops: ops, Dir: filepath.Join(dir, "lib"), RunDir: filepath.Join(dir, "run"), Log: log.New(io.Discard, "", 0),
		Online: func(context.Context) bool { return e.online },
		BootID: func() string { return "boot-1" },
		Reexec: func() error { return errors.New("not in a test") },
		Apt: func(_ context.Context, status func(string), argv ...string) (string, int, error) {
			cmd := strings.Join(argv, " ")
			e.apt = append(e.apt, cmd)
			for k, out := range e.fail {
				if strings.Contains(cmd, k) {
					return out, 100, nil
				}
			}
			return "", 0, nil
		},
		Sleep: func(ctx context.Context, d time.Duration) error {
			e.slept += d
			if st := ReadFirstRun(e.Dir, e.RunDir); st != nil {
				e.states = append(e.states, *st)
			}
			if e.onWait != nil {
				e.onWait(e.slept)
			}
			if e.slept > 24*time.Hour {
				t.Fatal("the first run waits for ever")
			}
			return ctx.Err()
		},
	}
	if err := os.MkdirAll(e.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.RunDir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.write(firstRunPendingFile, "")
	e.write(firstRunImageFile, "{}")
	return e
}

func (e *frEnv) write(name, s string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.Dir, name), []byte(s), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *frEnv) mustRun() {
	e.t.Helper()
	if err := e.Run(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *frEnv) over() bool { return ReadFirstRun(e.Dir, e.RunDir) == nil }

func (e *frEnv) sawState(state string) *FirstRunState {
	for i := range e.states {
		if e.states[i].State == state {
			return &e.states[i]
		}
	}
	return nil
}

func (e *frEnv) rebooted() bool {
	for _, c := range e.run.calls {
		if c == "systemctl --no-block reboot" {
			return true
		}
	}
	return false
}

func TestFirstRunNothingToUpdate(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.mustRun()
	if !e.over() || e.rebooted() {
		t.Fatalf("over %v, rebooted %v", e.over(), e.rebooted())
	}
	if !IsImageInstall(e.Dir) {
		t.Fatal("the image mark must stay: setup still needs it")
	}
	all := strings.Join(e.apt, "\n")
	if strings.Contains(all, "full-upgrade") {
		t.Fatalf("nothing to upgrade, yet:\n%s", all)
	}
	// nodespot comes before the system, a repair before both
	want := []string{"dpkg", "-f install", "nodespot.list", "install nodespot", "apt-get update"}
	i := 0
	for _, c := range e.apt {
		if i < len(want) && strings.Contains(c, want[i]) {
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("missing %q in\n%s", want[i], all)
	}
}

func TestFirstRunRestart(t *testing.T) {
	const kernel = "Inst linux-image-rpi-v8 [1:6.18.60-1] (1:6.18.65-1 Raspberry Pi Foundation:stable [arm64])\n"
	e := newFirstRunEnv(t, kernel)
	// The machine goes down during the wait after the reboot command.
	ctx, cancel := context.WithCancel(context.Background())
	e.onWait = func(time.Duration) {
		if e.rebooted() {
			cancel()
		}
	}
	if err := e.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !e.rebooted() || e.over() || e.sawState(FirstRunRestarting) == nil {
		t.Fatalf("rebooted %v, over %v, states %+v", e.rebooted(), e.over(), e.states)
	}
	// after the restart
	e.onWait = nil
	e.apt, e.run.calls = nil, nil
	e.BootID = func() string { return "boot-2" }
	e.mustRun()
	if !e.over() || e.rebooted() || len(e.apt) != 0 {
		t.Fatalf("after the restart: over %v, rebooted %v, apt %v", e.over(), e.rebooted(), e.apt)
	}
}

func TestFirstRunRebootDoesNotHappen(t *testing.T) {
	e := newFirstRunEnv(t, "Inst systemd [257.13-1] (257.14-1 Debian:13/stable [arm64])\n")
	e.mustRun()
	if !e.rebooted() || !e.over() {
		t.Fatal("setup must open when the restart fails")
	}
}

func TestFirstRunNoRestartForOrdinaryPackages(t *testing.T) {
	e := newFirstRunEnv(t, "Inst tzdata [2026a] (2026b Debian:13/stable [all])\n")
	e.mustRun()
	if e.rebooted() || !e.over() {
		t.Fatal("tzdata needs no restart")
	}
	if !strings.Contains(strings.Join(e.apt, "\n"), "full-upgrade") {
		t.Fatal("no upgrade")
	}
}

// A power cut after the kernel was installed: the second start finds nothing
// to upgrade any more but still restarts.
func TestFirstRunRestartSurvivesPowerCut(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.write("restart", "")
	ctx, cancel := context.WithCancel(context.Background())
	e.onWait = func(time.Duration) {
		if e.rebooted() {
			cancel()
		}
	}
	_ = e.Run(ctx)
	if !e.rebooted() {
		t.Fatal("no restart")
	}
}

func TestFirstRunOffline(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.online = false
	e.onWait = func(d time.Duration) {
		if d > time.Hour {
			e.online = true
		}
	}
	e.mustRun()
	if st := e.sawState(FirstRunOffline); st == nil || st.Step != FirstRunNetwork {
		t.Fatalf("offline not shown: %+v", e.states)
	}
	if !e.over() || len(e.apt) == 0 {
		t.Fatal("must go on by itself once online")
	}
}

func TestFirstRunOfflineContinue(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.online = false
	e.Ops.FirstRun = FirstRunPaths{Dir: e.Dir, RunDir: e.RunDir}
	if err := e.Ops.FirstRunAction(FirstRunContinue); !errors.Is(err, ErrBusy) {
		t.Fatalf("an action before it waits: %v", err)
	}
	e.onWait = func(time.Duration) {
		if st := ReadFirstRun(e.Dir, e.RunDir); st.State == FirstRunOffline {
			if err := e.Ops.FirstRunAction(FirstRunContinue); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.mustRun()
	if !e.over() || len(e.apt) != 0 {
		t.Fatalf("over %v, apt %v", e.over(), e.apt)
	}
}

func TestFirstRunClockNeverSynced(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.run.rules["timedatectl show"] = resp{out: "no\n"}
	e.mustRun()
	if e.slept < firstRunClockTime || e.slept > firstRunOfflineTime {
		t.Fatalf("waited %s", e.slept)
	}
	if e.sawState(FirstRunOffline) != nil {
		t.Fatal("shown as offline while online")
	}
}

func TestFirstRunFailedRetryAndContinue(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.Ops.FirstRun = FirstRunPaths{Dir: e.Dir, RunDir: e.RunDir}
	e.fail["install nodespot"] = "Reading...\nE: Failed to fetch something\nE: more\n"
	retried := false
	e.onWait = func(time.Duration) {
		st := ReadFirstRun(e.Dir, e.RunDir)
		if st == nil || st.State != FirstRunFailed {
			return
		}
		if st.Step != FirstRunNodespot || st.Error != "Updating nodespot failed: Failed to fetch something" {
			t.Fatalf("%+v", st)
		}
		act := FirstRunRetry
		if retried {
			act = FirstRunContinue
		}
		retried = true
		if err := e.Ops.FirstRunAction(act); err != nil {
			t.Fatal(err)
		}
	}
	e.mustRun()
	n := strings.Count(strings.Join(e.apt, "\n"), "install nodespot")
	if n != 2*firstRunTries || !e.over() {
		t.Fatalf("%d tries, over %v", n, e.over())
	}
}

func TestFirstRunWaitsForAptLock(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.fail["nodespot.list"] = "E: Could not get lock /var/lib/apt/lists/lock. It is held by process 712 (apt-get)\n"
	e.onWait = func(d time.Duration) {
		if d > 5*time.Minute {
			delete(e.fail, "nodespot.list")
		}
	}
	e.mustRun()
	if e.sawState(FirstRunFailed) != nil {
		t.Fatal("a lock is not a failure")
	}
}

func TestFirstRunReexecAfterNodespotUpdate(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	stop := errors.New("exec")
	n := 0
	e.run.hook = func(cmd string) {
		if strings.HasPrefix(cmd, "dpkg-query") {
			// the hook runs after this answer was chosen
			if n++; n == 1 {
				e.run.rules["dpkg-query"] = resp{out: "1.8.11"}
			}
		}
	}
	reexec := false
	e.Reexec = func() error { reexec = true; return stop }
	e.mustRun()
	if !reexec {
		t.Fatalf("the new helper was not started (%d version checks)", n)
	}
	// The new helper goes on with the system, and the page stays there.
	e2 := newFirstRunEnv(t, simNothing)
	e2.write(firstRunPendingFile, `{"nodespotDone":true}`)
	e2.run.rules["timedatectl show"] = resp{out: "no\n"} // makes it sleep, so states are recorded
	e2.mustRun()
	if strings.Contains(strings.Join(e2.apt, "\n"), "install nodespot") {
		t.Fatal("nodespot updated twice")
	}
	for _, st := range e2.states {
		if st.Step != FirstRunSystem {
			t.Fatalf("the page went back to %q", st.Step)
		}
	}
}

func TestFirstRunNotPending(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	if err := os.Remove(filepath.Join(e.Dir, firstRunPendingFile)); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	if len(e.apt)+len(e.run.calls) != 0 {
		t.Fatal("it did something")
	}
}

func TestFirstRunProgress(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	e.defaults()
	for _, c := range []struct {
		line, phase string
		percent     int
	}{
		{"dlstatus:1:0:Retrieving file 1 of 96", "download", 0},
		{"dlstatus:12:33.4218:Retrieving file 12 of 96", "download", 33},
		{"pmstatus:dpkg-exec:0:Running dpkg", "install", 0},
		{"pmstatus:libc6:arm64:41.6667:Unpacking libc6:arm64 (arm64)", "install", 41},
		{"pmerror:x:99:broken", "install", 41},
		{"nonsense", "install", 41},
		{"pmstatus:x:250:odd", "install", 100},
	} {
		e.progress(c.line)
		if e.st.Phase != c.phase || e.st.Percent == nil || *e.st.Percent != c.percent {
			t.Fatalf("%q: %+v", c.line, e.st)
		}
	}
}

func TestExecAptStatus(t *testing.T) {
	defer func(d time.Duration) { aptWaitDelay = d }(aptWaitDelay)
	aptWaitDelay = 200 * time.Millisecond
	var got []string
	out, code, err := execApt(context.Background(), func(l string) { got = append(got, l) },
		"sh", "-c", "echo pmstatus:a:50:x >&3; echo out; echo E: bad >&2; sleep 30 & exit 7")
	if err != nil || code != 7 || out != "out\nE: bad\n" && out != "E: bad\nout\n" {
		t.Fatalf("%q %d %v", out, code, err)
	}
	if len(got) != 1 || got[0] != "pmstatus:a:50:x" {
		t.Fatalf("%q", got)
	}
	if out, code, err := execApt(context.Background(), func(string) {}, "sh", "-c", "echo ok; sleep 30 &"); err != nil || code != 0 || out != "ok\n" {
		t.Fatalf("a left-over process: %q %d %v", out, code, err)
	}
}

func TestSystemLogin(t *testing.T) {
	dir := t.TempDir()
	run := &fakeRunner{rules: map[string]resp{
		"id -u -- nodespot": {out: "1000\n"}, "id -nG -- nodespot": {out: "nodespot adm sudo gpio\n"},
		"id -u -- guest": {out: "1001\n"}, "id -nG -- guest": {out: "guest users\n"},
		"id -u -- root":    {out: "0\n"},
		"id -u -- nobody2": {out: "id: 'nobody2': no such user\n", code: 1},
	}}
	checked := 0
	o := &Ops{Run: run, FirstRun: FirstRunPaths{Dir: dir, FailDelay: time.Nanosecond,
		CheckPassword: func(_ context.Context, u, p string) (bool, error) { checked++; return p == "right password", nil }}}
	if _, err := o.SystemLogin(context.Background(), "nodespot", "right password"); err == nil || checked != 0 {
		t.Fatal("a normal install must not check Linux passwords")
	}
	if err := os.WriteFile(filepath.Join(dir, firstRunImageFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user, pw string
		ok       bool
	}{
		{"nodespot", "right password", true},
		{"nodespot", "wrong", false},
		{"nodespot", "", false},
		{"nodespot", "right password\nx", false},
		{"guest", "right password", false}, // not in sudo
		{"root", "right password", false},
		{"nobody2", "right password", false},
		{"-u", "right password", false},
		{"a b", "right password", false},
	} {
		ok, err := o.SystemLogin(context.Background(), c.user, c.pw)
		if err != nil || ok != c.ok {
			t.Errorf("%q/%q: %v %v", c.user, c.pw, ok, err)
		}
	}
}

// On a Pi the hat's serial port and the display's bus are prepared, also when
// the user skipped the updates, and the restart makes them work.
func TestFirstRunPreparesTheHat(t *testing.T) {
	for _, skip := range []bool{false, true} {
		e := newFirstRunEnv(t, "")
		g := newRFRig(t, "Raspberry Pi 4 Model B Rev 1.4", "console=serial0,115200 console=tty1 root=PARTUUID=0-02 rootwait\n", "[all]\n")
		e.Ops.RF = g.paths()
		e.Ops.I2C = I2CPaths{ModulesDir: t.TempDir(), SysModule: filepath.Join(g.dir, "no-module")}
		if skip {
			e.online = false
			e.Ops.FirstRun = FirstRunPaths{Dir: e.Dir, RunDir: e.RunDir}
			e.onWait = func(time.Duration) {
				if st := ReadFirstRun(e.Dir, e.RunDir); st != nil && st.State == FirstRunOffline {
					_ = e.Ops.FirstRunAction(FirstRunContinue)
				}
			}
		}
		restarted := false
		boot := "boot-1"
		e.BootID = func() string { return boot }
		e.run.hook = func(cmd string) {
			if strings.HasPrefix(cmd, "systemctl --no-block reboot") {
				restarted = true
			}
		}
		if err := e.Run(context.Background()); err != nil {
			t.Fatal(skip, err)
		}
		if !restarted {
			t.Fatal(skip, "no restart")
		}
		if got := g.read(t, "cmdline.txt"); strings.Contains(got, "serial0") || !strings.Contains(got, "console=tty1 root=PARTUUID=0-02") {
			t.Errorf("%v cmdline.txt %q", skip, got)
		}
		cfg := g.read(t, "config.txt")
		for _, want := range []string{"enable_uart=1", "dtoverlay=disable-bt", "dtparam=i2c_arm=on"} {
			if !strings.Contains(cfg, want) {
				t.Errorf("%v config.txt has no %s: %q", skip, want, cfg)
			}
		}
	}
}

// The time a try takes counts too: without DNS each one waits for a timeout.
func TestFirstRunOfflineCountsSlowTries(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	clock := time.Now()
	e.Ops.Now = func() time.Time { return clock }
	tries := 0
	e.Online = func(context.Context) bool {
		tries++
		clock = clock.Add(10 * time.Second)
		return e.sawState(FirstRunOffline) != nil
	}
	e.mustRun()
	if tries != 17 { // 15 tries of 12 s are 3 minutes; the state shows at the next wait
		t.Fatalf("%d tries, slept %s", tries, e.slept)
	}
}

func TestReadFirstRunDuringTheRestart(t *testing.T) {
	e := newFirstRunEnv(t, simNothing)
	if st := ReadFirstRun(e.Dir, e.RunDir); st == nil || st.State != FirstRunRunning {
		t.Fatalf("%+v", st)
	}
	e.write(firstRunPendingFile, `{"nodespotDone":true,"restartBoot":"boot-1"}`)
	if st := ReadFirstRun(e.Dir, e.RunDir); st == nil || st.State != FirstRunRestarting {
		t.Fatalf("%+v", st)
	}
}
