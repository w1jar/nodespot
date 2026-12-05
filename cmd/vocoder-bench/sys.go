package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// startCPU waits until at, reads the CPU time of pid, and returns a function
// that reports the process's CPU use since then (percent of one core) or
// "n/a" if it cannot be read.
func startCPU(pid int, at time.Time) func() string {
	type snap struct {
		ticks float64
		t     time.Time
	}
	ch := make(chan snap, 1)
	go func() {
		time.Sleep(time.Until(at))
		t, ok := cpuTicks(pid)
		if !ok {
			t = -1
		}
		ch <- snap{t, time.Now()}
	}()
	return func() string {
		a := <-ch
		b, ok := cpuTicks(pid)
		if !ok || a.ticks < 0 {
			return "n/a"
		}
		// USER_HZ is 100 on Linux.
		return fmt.Sprintf("%.1f", (b-a.ticks)/100/time.Since(a.t).Seconds()*100)
	}
}

// cpuTicks is utime+stime of pid from /proc/<pid>/stat, in clock ticks.
func cpuTicks(pid int) (float64, bool) {
	if pid <= 0 {
		return 0, false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	s := string(b)
	i := strings.LastIndex(s, ")") // the name may hold spaces
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(s[i+1:]) // f[0] is field 3 (state)
	if len(f) < 13 {
		return 0, false
	}
	u, e1 := strconv.ParseFloat(f[11], 64)
	k, e2 := strconv.ParseFloat(f[12], 64)
	return u + k, e1 == nil && e2 == nil
}

// pidOfUDP finds a process with a UDP socket bound to the port of addr, or 0.
func pidOfUDP(addr string) int {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return 0
	}
	port, err := strconv.Atoi(addr[i+1:])
	if err != nil {
		return 0
	}
	want := fmt.Sprintf(":%04X", port)
	inodes := map[string]bool{}
	for _, f := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n")[1:] {
			c := strings.Fields(l)
			if len(c) > 9 && strings.HasSuffix(c[1], want) && c[9] != "0" {
				inodes["socket:["+c[9]+"]"] = true
			}
		}
	}
	if len(inodes) == 0 {
		return 0
	}
	fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range fds {
		if l, err := os.Readlink(fd); err == nil && inodes[l] {
			p, _ := strconv.Atoi(strings.Split(fd, "/")[2])
			return p
		}
	}
	return 0
}

func pidStr(pid int) string {
	if pid <= 0 {
		return "n/a"
	}
	return strconv.Itoa(pid)
}

// load is the 1-minute load average, or "n/a".
func load() string {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "n/a"
	}
	if f := strings.Fields(string(b)); len(f) > 0 {
		return f[0]
	}
	return "n/a"
}

func boardModel() string {
	b, err := os.ReadFile("/proc/device-tree/model")
	if err != nil {
		return "n/a"
	}
	return strings.TrimSpace(strings.Trim(string(b), "\x00"))
}

// cpuModel is the CPU name and core count from /proc/cpuinfo.
func cpuModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "n/a"
	}
	cores, name := 0, ""
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "processor":
			cores++
		case name == "" && (k == "model name" || k == "Model" || k == "Hardware"):
			name = v
		}
	}
	if name == "" {
		name = "unknown"
	}
	return fmt.Sprintf("%s, %d core(s)", name, cores)
}
