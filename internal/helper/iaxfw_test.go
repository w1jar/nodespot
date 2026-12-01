package helper

import (
	"context"
	"errors"
	"os"
	"testing"
)

func iaxRules() map[string]resp {
	return map[string]resp{
		"firewall-cmd --state":                                   {out: "running\n"},
		"firewall-cmd --query-service=nodespot-iax":              {code: 1},
		"firewall-cmd --permanent --query-service=nodespot-iax":  {code: 1},
		"firewall-cmd --permanent --add-service=nodespot-iax":    {out: "success"},
		"firewall-cmd --add-service=nodespot-iax":                {out: "success"},
		"firewall-cmd --permanent --remove-service=nodespot-iax": {out: "success"},
		"firewall-cmd --remove-service=nodespot-iax":             {out: "success"},
		"firewall-cmd --reload":                                  {out: "success"},
	}
}

func TestIAXFirewallOpenClose(t *testing.T) {
	r := iaxRules()
	f := &fakeRunner{rules: r}
	set := func(k string, code int) { f.mu.Lock(); r[k] = resp{code: code}; f.mu.Unlock() }
	f.hook = func(cmd string) {
		switch cmd {
		case "firewall-cmd --permanent --add-service=nodespot-iax":
			set("firewall-cmd --permanent --query-service=nodespot-iax", 0)
		case "firewall-cmd --add-service=nodespot-iax":
			set("firewall-cmd --query-service=nodespot-iax", 0)
		case "firewall-cmd --permanent --remove-service=nodespot-iax":
			set("firewall-cmd --permanent --query-service=nodespot-iax", 1)
		case "firewall-cmd --remove-service=nodespot-iax":
			set("firewall-cmd --query-service=nodespot-iax", 1)
		}
	}
	o := &Ops{Run: f}
	fw, err := o.IAXFirewall(context.Background(), true)
	if err != nil || !fw.Present || !fw.Running || !fw.Open {
		t.Fatalf("open: %+v %v", fw, err)
	}
	if f.called("firewall-cmd --reload") != 0 || f.called("firewall-cmd --permanent --add-service=nodespot-iax") != 1 || f.called("firewall-cmd --add-service=nodespot-iax") != 1 {
		t.Fatalf("calls %v", f.calls)
	}
	// Opening again changes nothing.
	n := len(f.calls)
	if fw, err = o.IAXFirewall(context.Background(), true); err != nil || !fw.Open {
		t.Fatalf("open again: %+v %v", fw, err)
	}
	if f.called("firewall-cmd --permanent --add-service") != 1 || f.called("firewall-cmd --add-service") != 1 {
		t.Fatalf("re-added: %v", f.calls[n:])
	}
	fw, err = o.IAXFirewall(context.Background(), false)
	if err != nil || fw.Open {
		t.Fatalf("close: %+v %v", fw, err)
	}
	if f.called("firewall-cmd --permanent --remove-service=nodespot-iax") != 1 || f.called("firewall-cmd --remove-service=nodespot-iax") != 1 {
		t.Fatalf("calls %v", f.calls)
	}
	// Closing again changes nothing.
	if _, err = o.IAXFirewall(context.Background(), false); err != nil || f.called("firewall-cmd --permanent --remove-service") != 1 {
		t.Fatalf("close again: %v %v", err, f.calls)
	}
}

func TestIAXFirewallReloadsForNewService(t *testing.T) {
	r := iaxRules()
	r["firewall-cmd --permanent --add-service=nodespot-iax"] = resp{out: "Error: INVALID_SERVICE: nodespot-iax", code: 101}
	f := &fakeRunner{rules: r}
	f.hook = func(cmd string) {
		if cmd == "firewall-cmd --reload" {
			f.mu.Lock()
			r["firewall-cmd --permanent --add-service=nodespot-iax"] = resp{out: "success"}
			f.mu.Unlock()
		}
	}
	if _, err := (&Ops{Run: f}).IAXFirewall(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if f.called("firewall-cmd --reload") != 1 || f.called("firewall-cmd --permanent --add-service=nodespot-iax") != 2 {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestIAXFirewallFailure(t *testing.T) {
	r := iaxRules()
	r["firewall-cmd --permanent --add-service=nodespot-iax"] = resp{out: "Error: INVALID_SERVICE", code: 101}
	f := &fakeRunner{rules: r}
	if _, err := (&Ops{Run: f}).IAXFirewall(context.Background(), true); err == nil {
		t.Fatal("expected an error")
	}
}

func TestIAXFirewallWithoutFirewalld(t *testing.T) {
	// Not installed: nothing to do, no error.
	f := &fakeRunner{rules: map[string]resp{"firewall-cmd": {err: errors.New("not found")}}}
	fw, err := (&Ops{Run: f}).IAXFirewall(context.Background(), true)
	if err != nil || fw.Present || len(f.calls) != 1 {
		t.Fatalf("%+v %v %v", fw, err, f.calls)
	}
	// Installed but stopped: nothing either.
	f = &fakeRunner{rules: map[string]resp{"firewall-cmd --state": {out: "not running\n", code: 252}}}
	fw, err = (&Ops{Run: f}).IAXFirewall(context.Background(), false)
	if err != nil || !fw.Present || fw.Running || len(f.calls) != 1 {
		t.Fatalf("%+v %v %v", fw, err, f.calls)
	}
}

func TestIAXFirewallOverSocket(t *testing.T) {
	r := map[string]resp{"firewall-cmd": {err: errors.New("absent")}}
	c, _ := startServer(t, &Ops{Run: &fakeRunner{rules: r}}, PeerUID, []uint32{0, uint32(os.Getuid())})
	if fw, err := c.IAXFirewallOpen(context.Background()); err != nil || fw.Present {
		t.Fatalf("open: %+v %v", fw, err)
	}
	if fw, err := c.IAXFirewallClose(context.Background()); err != nil || fw.Present {
		t.Fatalf("close: %+v %v", fw, err)
	}
}
