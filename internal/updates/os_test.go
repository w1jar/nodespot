package updates

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/helper"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) GetSetting(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.m[k]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}
func (s *memSettings) SetSetting(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[k] = v
	return nil
}

type osFake struct {
	mu     sync.Mutex
	checks int
	err    error
	job    string
	block  chan struct{}
	reboot bool
	pkgs   []string
	stErr  error
}

func (f *osFake) OSCheck(context.Context) (helper.OSStatus, error) {
	f.mu.Lock()
	f.checks++
	err, blk := f.err, f.block
	f.mu.Unlock()
	if blk != nil {
		<-blk
	}
	if err != nil {
		return helper.OSStatus{}, err
	}
	return helper.OSStatus{Packages: []helper.OSPackage{{Name: "a", From: "1", To: "2"}, {Name: "b", From: "1", To: "2", Security: true}}}, nil
}
func (f *osFake) OSStatus(context.Context) (helper.OSStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stErr != nil {
		return helper.OSStatus{}, f.stErr
	}
	return helper.OSStatus{Job: f.job, RebootRequired: f.reboot, RebootPkgs: f.pkgs}, nil
}
func (f *osFake) OSApply(context.Context) (helper.OSStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.job == helper.JobRunning {
		return helper.OSStatus{}, helper.ErrBusy
	}
	f.job = helper.JobRunning
	return helper.OSStatus{Job: f.job}, nil
}
func (f *osFake) Reboot(context.Context) error { return nil }
func (f *osFake) count() int                   { f.mu.Lock(); defer f.mu.Unlock(); return f.checks }

func fastOS(h OSHelper, s Settings) *OSManager {
	m := NewOS(h, s)
	m.FirstCheck, m.Tick, m.Retry, m.BusyRetry, m.HelperTimeout = 10*time.Millisecond, 5*time.Millisecond, time.Hour, time.Hour, time.Second
	return m
}

func runFor(m *OSManager, d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	m.Run(ctx)
}

// runUntil runs m until cond holds (bounded generously for a loaded CI
// runner), then for settle more so that any extra, unwanted work would
// show, and stops it.
func runUntil(t *testing.T, m *OSManager, cond func() bool, settle time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the scheduler")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(settle)
}

func TestOSSchedulerChecksOnceAndPersists(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	m := fastOS(f, s)
	runUntil(t, m, func() bool { return f.count() >= 1 }, 150*time.Millisecond)
	if f.count() != 1 {
		t.Fatalf("checks: %d (once per interval)", f.count())
	}
	c := m.Counts()
	if c.Count != 2 || c.Security != 1 {
		t.Fatalf("%+v", c)
	}
	// a restart within 24 h does not check again and still knows the result
	m2 := fastOS(f, s)
	runFor(m2, 200*time.Millisecond)
	if f.count() != 1 {
		t.Fatalf("re-checked after a restart: %d", f.count())
	}
	if c := m2.Counts(); c.Count != 2 || c.Security != 1 {
		t.Fatalf("restored: %+v", c)
	}
	in := m2.Info(context.Background())
	if in.CheckedAt == nil || len(in.Packages) != 2 {
		t.Fatalf("%+v", in)
	}
}

func TestOSSchedulerStaleCheckRuns(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	_ = s.SetSetting(keyOSChecked, time.Now().Add(-25*time.Hour).UTC().Format(time.RFC3339))
	m := fastOS(f, s)
	runUntil(t, m, func() bool { return f.count() >= 1 }, 150*time.Millisecond)
	if f.count() != 1 {
		t.Fatalf("checks: %d", f.count())
	}
	// "daily": a fake clock a day later makes the next one due
	var skew atomic.Int64
	f2, s2 := &osFake{}, &memSettings{}
	m2 := fastOS(f2, s2)
	m2.Now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	// Skew the clock only once the first check has been recorded (skewing
	// earlier would stamp that check a day ahead), then wait for the second
	// instead of trusting fixed sleeps.
	runUntil(t, m2, func() bool {
		if _, err := s2.GetSetting(keyOSChecked); err == nil {
			skew.Store(int64(25 * time.Hour))
		}
		return f2.count() >= 2
	}, 0)
	if f2.count() < 2 {
		t.Fatalf("no daily re-check: %d", f2.count())
	}
}

func TestOSSchedulerFailureRetriesLater(t *testing.T) {
	f := &osFake{err: errors.New("boom")}
	s := &memSettings{}
	m := fastOS(f, s)
	runUntil(t, m, func() bool { return f.count() >= 1 }, 150*time.Millisecond)
	if f.count() != 1 {
		t.Fatalf("a failed check was retried at once: %d", f.count())
	}
	in := m.Info(context.Background())
	if in.Error == nil || in.CheckedAt != nil {
		t.Fatalf("%+v", in)
	}
	if _, err := s.GetSetting(keyOSChecked); err == nil {
		t.Fatal("a failed check must not be recorded as done")
	}
}

func TestOSManualCheckAndConcurrency(t *testing.T) {
	f := &osFake{block: make(chan struct{})}
	m := fastOS(f, &memSettings{})
	ctx := context.Background()
	started, err := m.StartCheck(ctx)
	if err != nil || !started {
		t.Fatalf("%v %v", started, err)
	}
	if !m.Info(ctx).Checking {
		t.Fatal("not checking")
	}
	if started, err = m.StartCheck(ctx); err != nil || started {
		t.Fatalf("second check: %v %v", started, err)
	}
	close(f.block)
	deadline := time.Now().Add(10 * time.Second)
	for m.Info(ctx).Checking && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.count() != 1 || m.Counts().Count != 2 {
		t.Fatalf("%d %+v", f.count(), m.Counts())
	}
	// not while an upgrade runs
	f.mu.Lock()
	f.job = helper.JobRunning
	f.mu.Unlock()
	if _, err := m.StartCheck(ctx); !errors.Is(err, helper.ErrBusy) {
		t.Fatalf("%v", err)
	}
	if _, err := m.Apply(ctx); !errors.Is(err, helper.ErrBusy) {
		t.Fatalf("%v", err)
	}
}

func TestOSApplyRechecksAfterJob(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	m := fastOS(f, s)
	if _, err := m.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetSetting(keyOSRecheck); v != "1" {
		t.Fatal("recheck flag not persisted")
	}
	time.Sleep(50 * time.Millisecond)
	if f.count() != 0 {
		t.Fatal("checked while the job runs")
	}
	f.mu.Lock()
	f.job = helper.JobSucceeded
	f.mu.Unlock()
	deadline := time.Now().Add(10 * time.Second)
	for f.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.count() != 1 {
		t.Fatalf("checks: %d", f.count())
	}
	for i := 0; i < 2000; i++ {
		if v, _ := s.GetSetting(keyOSRecheck); v == "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("flag not cleared")
}

func TestOSPendingRecheckSurvivesRestart(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	_ = s.SetSetting(keyOSChecked, time.Now().UTC().Format(time.RFC3339))
	_ = s.SetSetting(keyOSRecheck, "1")
	runUntil(t, fastOS(f, s), func() bool { return f.count() >= 1 }, 150*time.Millisecond)
	if f.count() != 1 {
		t.Fatalf("checks: %d", f.count())
	}
}

func persistReboot(s *memSettings) {
	_ = s.SetSetting(keyOSChecked, time.Now().UTC().Format(time.RFC3339))
	_ = s.SetSetting(keyOSResult, `{"packages":[],"keptBack":[],"reboot":true,"rebootPkgs":["linux-image"]}`)
}

func TestOSRebootFollowsLiveMarkerOnStart(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	persistReboot(s)
	m := fastOS(f, s)
	var n atomic.Int32
	m.OnChange = func() { n.Add(1) }
	runUntil(t, m, func() bool { return n.Load() >= 1 }, 20*time.Millisecond)
	if c := m.Counts(); c.Reboot {
		t.Fatalf("stale reboot flag: %+v", c)
	}
	if v, _ := s.GetSetting(keyOSResult); !strings.Contains(v, `"reboot":false`) {
		t.Fatalf("not persisted: %s", v)
	}
}

func TestOSRebootMarkerAppearsOnTick(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	_ = s.SetSetting(keyOSChecked, time.Now().UTC().Format(time.RFC3339))
	m := fastOS(f, s)
	var n atomic.Int32
	m.OnChange = func() { n.Add(1) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	f.mu.Lock()
	f.reboot, f.pkgs = true, []string{"libc6"}
	f.mu.Unlock()
	for deadline := time.Now().Add(10 * time.Second); !m.Counts().Reboot; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("reboot flag never appeared")
		}
	}
	if n.Load() < 1 {
		t.Fatal("OnChange not called")
	}
}

func TestOSInfoReboot(t *testing.T) {
	f, s := &osFake{}, &memSettings{}
	persistReboot(s)
	m := fastOS(f, s)
	var n atomic.Int32
	m.OnChange = func() { n.Add(1) }
	if in := m.Info(context.Background()); in.RebootRequired || n.Load() != 1 {
		t.Fatalf("%+v changes=%d", in, n.Load())
	}
	if m.Counts().Reboot {
		t.Fatal("Counts still stale")
	}
	m.Info(context.Background())
	if n.Load() != 1 {
		t.Fatalf("OnChange without change: %d", n.Load())
	}
}

func TestOSRebootKeptOnHelperError(t *testing.T) {
	f, s := &osFake{stErr: errors.New("down")}, &memSettings{}
	persistReboot(s)
	m := fastOS(f, s)
	var n atomic.Int32
	m.OnChange = func() { n.Add(1) }
	m.refreshReboot(context.Background())
	m.Info(context.Background())
	if !m.Counts().Reboot || n.Load() != 0 {
		t.Fatalf("flipped on helper error (changes=%d)", n.Load())
	}
}

// checkFake returns a fixed check result.
type checkFake struct {
	osFake
	st helper.OSStatus
}

func (f *checkFake) OSCheck(context.Context) (helper.OSStatus, error) { return f.st, nil }

func TestOSHidesOwnPackage(t *testing.T) {
	f := &checkFake{st: helper.OSStatus{
		Packages: []helper.OSPackage{
			{Name: "nodespot", From: "1.7.2", To: "1.7.3", Security: true},
			{Name: "nodespot-extra", From: "1", To: "2"},
			{Name: "libssl3", From: "1", To: "2", Security: true},
		},
		KeptBack: []string{"nodespot", "raspi-firmware"},
	}}
	m := fastOS(f, &memSettings{})
	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	in := m.Info(context.Background())
	if len(in.Packages) != 2 || in.Packages[0].Name != "nodespot-extra" || in.Packages[1].Name != "libssl3" {
		t.Fatalf("packages: %+v", in.Packages)
	}
	if len(in.KeptBack) != 1 || in.KeptBack[0] != "raspi-firmware" {
		t.Fatalf("keptBack: %v", in.KeptBack)
	}
	if c := m.Counts(); c.Count != 2 || c.Security != 1 {
		t.Fatalf("counts: %+v", c)
	}
	if n := m.Names(10); len(n) != 2 || n[0] != "nodespot-extra" || n[1] != "libssl3" {
		t.Fatalf("names: %v", n)
	}
}

func TestOSOnlyOwnPackage(t *testing.T) {
	f := &checkFake{st: helper.OSStatus{Packages: []helper.OSPackage{{Name: "nodespot", From: "1.7.2", To: "1.7.3", Security: true}}, KeptBack: []string{"nodespot"}}}
	m := fastOS(f, &memSettings{})
	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	in := m.Info(context.Background())
	if in.Packages == nil || len(in.Packages) != 0 || in.KeptBack == nil || len(in.KeptBack) != 0 {
		t.Fatalf("%+v", in)
	}
	if c := m.Counts(); c.Count != 0 || c.Security != 0 {
		t.Fatalf("counts: %+v", c)
	}
	if n := m.Names(10); len(n) != 0 {
		t.Fatalf("names: %v", n)
	}
}

func TestOSHidesOwnPackageFromPersistedResult(t *testing.T) {
	s := &memSettings{m: map[string]string{keyOSChecked: time.Now().UTC().Format(time.RFC3339),
		keyOSResult: `{"packages":[{"name":"nodespot","from":"1","to":"2"}],"keptBack":[]}`}}
	m := fastOS(&osFake{}, s)
	if c := m.Counts(); c.Count != 0 {
		t.Fatalf("%+v", c)
	}
}
