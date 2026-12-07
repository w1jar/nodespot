package helper

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
)

func vocoder2Ops(t *testing.T, r map[string]resp, ports []int, probe bool) (*Ops, *fakeRunner) {
	t.Helper()
	if _, ok := r["dpkg-query"]; !ok {
		r["dpkg-query"] = resp{out: "installed"}
	}
	r["systemctl"] = resp{}
	f := &fakeRunner{rules: r}
	dir := t.TempDir()
	o := &Ops{
		Run:             f,
		Vocoder2Unit:    filepath.Join(dir, "sys", "nodespot-vocoder2.service"),
		Vocoder2File:    filepath.Join(dir, "run", "vocoder2"),
		Vocoder2Ports:   ports,
		Vocoder2Timeout: 50 * time.Millisecond,
		Vocoder2Probe:   func(context.Context, string) bool { return probe },
	}
	return o, f
}

func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func TestPickVocoder2PortSkipsBound(t *testing.T) {
	a, b := freePort(t), freePort(t)
	hold, err := net.ListenPacket("udp", "127.0.0.1:"+strconv.Itoa(a))
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	if got := pickVocoder2Port([]int{a, b}); got != b {
		t.Fatalf("got %d, want %d", got, b)
	}
	if got := pickVocoder2Port([]int{a}); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := pickVocoder2Port([]int{2470}); got != 0 {
		t.Fatal("2470 must never be picked")
	}
	for _, p := range (&Ops{}).vocoder2Ports() {
		if p == 2470 || p < 2471 || p > 2479 {
			t.Fatalf("default port %d", p)
		}
	}
}

func TestVocoder2UnitText(t *testing.T) {
	s := vocoder2UnitText(2473)
	for _, want := range []string{"IPAddressDeny=any\n", "IPAddressAllow=localhost\n",
		"ExecStart=/opt/md380-emu/qemu-arm-static /opt/md380-emu/md380-emu -S 2473\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %q", want, s)
		}
	}
	if strings.Contains(s, "[Install]") || strings.Count(s, "[Service]") != 1 {
		t.Error("not enabled at boot, one Service section")
	}
}

func TestVocoder2StartStop(t *testing.T) {
	p := freePort(t)
	o, f := vocoder2Ops(t, map[string]resp{}, []int{p}, true)
	res := o.Vocoder2Start(context.Background())
	addr := "127.0.0.1:" + strconv.Itoa(p)
	if !res.OK || res.Addr != addr {
		t.Fatalf("%+v", res)
	}
	if b, _ := os.ReadFile(o.Vocoder2File); string(b) != addr+"\n" {
		t.Fatalf("file %q", b)
	}
	unit, _ := os.ReadFile(o.Vocoder2Unit)
	if !strings.Contains(string(unit), "-S "+strconv.Itoa(p)) {
		t.Fatalf("unit %q", unit)
	}
	want := []string{"dpkg-query", "systemctl stop nodespot-vocoder2.service",
		"systemctl daemon-reload", "systemctl start nodespot-vocoder2.service"}
	if len(f.calls) != len(want) {
		t.Fatalf("calls %v", f.calls)
	}
	for i, w := range want {
		if !strings.HasPrefix(f.calls[i], w) {
			t.Errorf("call %d = %q, want %q", i, f.calls[i], w)
		}
	}
	for i := 0; i < 2; i++ { // idempotent
		if res := o.Vocoder2Stop(context.Background()); !res.OK {
			t.Fatalf("%+v", res)
		}
		if _, err := os.Stat(o.Vocoder2File); !os.IsNotExist(err) {
			t.Fatal("file not removed")
		}
	}
	if f.called("systemctl stop nodespot-vocoder2.service") != 3 {
		t.Fatal(f.calls)
	}
}

func TestVocoder2StopNotLoaded(t *testing.T) {
	o, _ := vocoder2Ops(t, map[string]resp{"systemctl": {code: 5}}, nil, true)
	o.Run.(*fakeRunner).rules["systemctl"] = resp{code: 5, out: "Unit not loaded."}
	if res := o.Vocoder2Stop(context.Background()); !res.OK {
		t.Fatalf("%+v", res)
	}
}

func TestVocoder2StartFailures(t *testing.T) {
	p := freePort(t)
	// not answering: stopped, no file
	o, f := vocoder2Ops(t, map[string]resp{}, []int{p}, false)
	os.MkdirAll(filepath.Dir(o.Vocoder2File), 0o755)
	os.WriteFile(o.Vocoder2File, []byte("stale\n"), 0o644)
	res := o.Vocoder2Start(context.Background())
	if res.OK || res.Reason == "" {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(o.Vocoder2File); !os.IsNotExist(err) {
		t.Fatal("file must be removed on failure")
	}
	if n := f.called("systemctl stop nodespot-vocoder2.service"); n != 2 {
		t.Fatalf("stops %d: %v", n, f.calls)
	}
	// not installed
	o, f = vocoder2Ops(t, map[string]resp{"dpkg-query": {code: 1}}, []int{p}, true)
	if res := o.Vocoder2Start(context.Background()); res.OK || !strings.Contains(res.Reason, "not installed") {
		t.Fatalf("%+v", res)
	}
	if f.called("systemctl start") != 0 {
		t.Fatal("must not start")
	}
	// no free port
	hold, _ := net.ListenPacket("udp", "127.0.0.1:"+strconv.Itoa(p))
	defer hold.Close()
	o, _ = vocoder2Ops(t, map[string]resp{}, []int{p}, true)
	if res := o.Vocoder2Start(context.Background()); res.OK || res.Reason != "no free port" {
		t.Fatalf("%+v", res)
	}
	// start command fails
	o, _ = vocoder2Ops(t, map[string]resp{}, []int{freePort(t)}, true)
	o.Run.(*fakeRunner).rules["systemctl start"] = resp{code: 1, out: "boom"}
	if res := o.Vocoder2Start(context.Background()); res.OK || !strings.Contains(res.Reason, "boom") {
		t.Fatalf("%+v", res)
	}
}

func TestVocoder2Probe(t *testing.T) {
	s, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := s.Addr()
	if !vocoder2Probe(context.Background(), addr) {
		t.Fatal("fake copy must answer")
	}
	s.Close()
	if vocoder2Probe(context.Background(), addr) {
		t.Fatal("closed copy must not answer")
	}
}
