package sa818

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openPTY returns a pseudo-terminal master and the path of its slave, which
// stands in for the Pi's UART.
func openPTY(t *testing.T) (*os.File, string) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { m.Close() })
	fd := int(m.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("unlock pty: %v", err)
	}
	n, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		t.Skipf("pty number: %v", err)
	}
	return m, fmt.Sprintf("/dev/pts/%d", n)
}

// module answers each line from the master like an SA818 and records them.
func module(m *os.File, lines chan<- string) {
	r := bufio.NewReader(m)
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			close(lines)
			return
		}
		l = strings.TrimSpace(l)
		lines <- l
		if reply := okModule(l); reply != "" {
			m.WriteString(reply)
		}
	}
}

func TestSerialOverPTY(t *testing.T) {
	m, slave := openPTY(t)
	// Hold the slave open: with no slave open, the master reads EIO.
	hold, err := os.OpenFile(slave, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("open pty slave: %v", err)
	}
	defer hold.Close()
	lines := make(chan string, 16)
	go module(m, lines)

	if err := Probe(slave, 2*time.Second); err != nil {
		t.Fatalf("probe over the pty: %v", err)
	}
	if l := <-lines; l != "AT+DMOCONNECT" {
		t.Errorf("probe sent %q", l)
	}

	// Program over the same port, as the node does over the UART.
	p, err := OpenSerial(slave)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	state := filepath.Join(t.TempDir(), "sa818.json")
	s := Settings{RxMHz: 145.0, TxMHz: 145.0, Squelch: 1, Bandwidth: 1, Volume: 8, Filters: DefaultFilters()}
	if err := NewProgrammer(p, state).Apply(s); err != nil {
		t.Fatalf("program over the pty: %v", err)
	}
	if st, err := LoadState(state); err != nil || st.Settings.RxMHz != 145.0 {
		t.Errorf("state %+v, %v", st, err)
	}
}
