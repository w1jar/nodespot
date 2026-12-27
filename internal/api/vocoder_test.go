package api_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/helper"
)

// vocoderSys is a fakeSys that also installs the vocoder: it records the
// calls and answers from st.
type vocoderSys struct {
	*fakeSys
	vmu        sync.Mutex
	st         helper.VocoderStatus
	installErr error
	installs   int
}

func (v *vocoderSys) VocoderStatus(context.Context) (helper.VocoderStatus, error) {
	v.vmu.Lock()
	defer v.vmu.Unlock()
	return v.st, nil
}

func (v *vocoderSys) VocoderInstall(context.Context) (helper.VocoderStatus, error) {
	v.vmu.Lock()
	defer v.vmu.Unlock()
	if v.installErr != nil {
		return helper.VocoderStatus{}, v.installErr
	}
	v.installs++
	if !(v.st.Installed && v.st.Active) {
		v.st.Job = "running"
	}
	return v.st, nil
}

type vocoderResp struct {
	Installed  bool     `json:"installed"`
	Active     bool     `json:"active"`
	Needed     []string `json:"needed"`
	Supported  bool     `json:"supported"`
	Reason     string   `json:"reason"`
	Job        string   `json:"job"`
	JobStarted string   `json:"jobStarted"`
}

func newVocoderEnv(t *testing.T, st helper.VocoderStatus) (*env, *vocoderSys) {
	t.Helper()
	vs := &vocoderSys{fakeSys: newFakeSys(), st: st}
	return newEnv(t, opts{sysHost: vs}), vs
}

func TestVocoderGet(t *testing.T) {
	t.Parallel()
	e, _ := newVocoderEnv(t, helper.VocoderStatus{Supported: true})
	var got vocoderResp
	if c := e.do("admin", "GET", "/api/vocoder", nil, &got); c != 200 {
		t.Fatalf("status %d", c)
	}
	if got.Installed || got.Active || !got.Supported {
		t.Fatalf("%+v", got)
	}
	// the AMBE modes of the node, and only those
	sort.Strings(got.Needed)
	want := "beacon,bm,nxdn,tgif,ysf" // the echo test only with its AMBE codec
	if strings.Join(got.Needed, ",") != want {
		t.Fatalf("needed %v, want %s", got.Needed, want)
	}
}

func TestVocoderGetInstalled(t *testing.T) {
	t.Parallel()
	e, _ := newVocoderEnv(t, helper.VocoderStatus{Supported: true, Installed: true, Active: true})
	var got vocoderResp
	if c := e.do("admin", "GET", "/api/vocoder", nil, &got); c != 200 || !got.Installed || !got.Active {
		t.Fatalf("%d %+v", c, got)
	}
}

func TestVocoderGetNoNode(t *testing.T) {
	t.Parallel()
	vs := &vocoderSys{fakeSys: newFakeSys(), st: helper.VocoderStatus{Supported: true}}
	e := newEnv(t, opts{sysHost: vs, noNode: true})
	var got vocoderResp
	if c := e.do("admin", "GET", "/api/vocoder", nil, &got); c != 200 || got.Needed == nil || len(got.Needed) != 0 {
		t.Fatalf("%d %+v", c, got)
	}
}

func TestVocoderInstall(t *testing.T) {
	t.Parallel()
	e, vs := newVocoderEnv(t, helper.VocoderStatus{Supported: true})
	var got vocoderResp
	if c := e.do("admin", "POST", "/api/vocoder/install", nil, &got); c != 202 || got.Job != "running" {
		t.Fatalf("%d %+v", c, got)
	}
	if vs.installs != 1 {
		t.Fatalf("installs %d", vs.installs)
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "vocoder.install" {
		t.Fatalf("audit %+v", aud)
	}
}

func TestVocoderInstallAlreadyInstalled(t *testing.T) {
	t.Parallel()
	e, _ := newVocoderEnv(t, helper.VocoderStatus{Supported: true, Installed: true, Active: true})
	var got vocoderResp
	if c := e.do("admin", "POST", "/api/vocoder/install", nil, &got); c != 200 || got.Job != "" || !got.Active {
		t.Fatalf("%d %+v", c, got)
	}
}

func TestVocoderInstallErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"unsupported", helper.ErrVocoderUnsupported, 409, "not_supported"},
		{"clock", helper.ErrVocoderClockUnset, 409, "clock_unset"},
		{"key", helper.ErrVocoderKeyMismatch, 502, "key_mismatch"},
		{"busy", helper.ErrBusy, 409, "update_running"},
		{"apt busy", helper.ErrAptBusy, 409, "apt_busy"},
		{"no helper", &helper.UnavailableError{Reason: "helper not running", Err: errors.New("dial")}, 503, "system_unavailable"},
		{"other", errors.New("systemd-run failed"), 502, "helper_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, vs := newVocoderEnv(t, helper.VocoderStatus{Supported: true})
			vs.installErr = tc.err
			expectErr(t, e, "admin", "POST", "/api/vocoder/install", nil, tc.code, tc.want)
		})
	}
}

func TestVocoderUnavailable(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	expectErr(t, e, "admin", "GET", "/api/vocoder", nil, 503, "system_unavailable")
	expectErr(t, e, "admin", "POST", "/api/vocoder/install", nil, 503, "system_unavailable")
	// a System helper without the vocoder ops is unavailable too
	e = newEnv(t, opts{sysHost: newFakeSys()})
	expectErr(t, e, "admin", "GET", "/api/vocoder", nil, 503, "system_unavailable")
}

func TestVocoderJobStarted(t *testing.T) {
	t.Parallel()
	e, _ := newVocoderEnv(t, helper.VocoderStatus{Supported: true, Job: "running", JobStarted: "2026-01-02T03:04:05Z"})
	var got vocoderResp
	if c := e.do("admin", "GET", "/api/vocoder", nil, &got); c != 200 || got.Job != "running" || got.JobStarted != "2026-01-02T03:04:05Z" {
		t.Fatalf("%d %+v", c, got)
	}
	e, _ = newVocoderEnv(t, helper.VocoderStatus{Supported: true})
	var raw map[string]any
	if c := e.do("admin", "GET", "/api/vocoder", nil, &raw); c != 200 {
		t.Fatal(c)
	}
	if _, ok := raw["jobStarted"]; ok {
		t.Fatalf("jobStarted present without a job: %v", raw)
	}
}

// Release goes through to the node and answers its status; with the
// software vocoder there is nothing pinned.
func TestVocoderRelease(t *testing.T) {
	t.Parallel()
	e, _ := newVocoderEnv(t, helper.VocoderStatus{Supported: true})
	var got map[string]any
	if c := e.do("admin", "POST", "/api/vocoder/release", nil, &got); c != 200 {
		t.Fatalf("status %d", c)
	}
	if _, ok := got["started"]; !ok {
		t.Fatalf("not a node status: %v", got)
	}
	if v, _ := got["vocoder"].(map[string]any); v["kind"] != nil || v["pinnedSlot"] != nil {
		t.Fatalf("vocoder in the status with the software vocoder: %v", v)
	}
	if c := e.do("", "POST", "/api/vocoder/release", nil, nil); c != 401 {
		t.Fatalf("anonymous: %d", c)
	}
}
