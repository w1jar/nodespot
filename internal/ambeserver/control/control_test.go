package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/ambe2"
	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
	"github.com/w1jar/nodespot/internal/ambeserver/server"
	"github.com/w1jar/nodespot/internal/ambeserver/softchip"
	"github.com/w1jar/nodespot/internal/dv/ambe2400"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
)

// software is a vocoder that answers at once: a frame of silence, or samples
// that are all 1000.
type software struct{}

func (software) Installed() bool                 { return true }
func (software) Open() (softchip.Vocoder, error) { return coder{}, nil }

type coder struct{}

func (coder) Encode(*softchip.PCM) (ambe2.Frame, error) { return ambe2.Silence, nil }
func (coder) Decode(ambe2.Frame) (*softchip.PCM, error) {
	var p softchip.PCM
	for i := range p {
		p[i] = 1000
	}
	return &p, nil
}
func (coder) Close() error          { return nil }
func (coder) Over() <-chan struct{} { return nil }
func (coder) Err() error            { return nil }

func freePort(t *testing.T) int {
	c, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// start runs a server with s, and a client for its socket.
func start(t *testing.T, s config.Settings, find bool) *Client {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	if err := s.Save(file); err != nil {
		t.Fatal(err)
	}
	a := app.Start(app.Options{File: file, Software: software{}, MayFind: func() bool { return find }})
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	web := Server(a)
	go web.Serve(l)
	t.Cleanup(func() { web.Close(); a.Close() })
	return NewClient(filepath.Join(dir, "s"))
}

// ready waits until the encoders work: a client's reset before that goes
// unanswered.
func ready(t *testing.T, c *Client) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		st, err := c.Status(context.Background())
		if err == nil && !slices.ContainsFunc(st.Encoders, func(e server.Status) bool { return !e.Ready }) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("not ready: %+v %v", st.Encoders, err)
		}
	}
}

// outside is an address of this machine that is not loopback.
func outside(t *testing.T) string {
	l, _ := net.InterfaceAddrs()
	for _, a := range l {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
			return n.IP.String()
		}
	}
	t.Skip("no network")
	return ""
}

func codes(t *testing.T, host string, port int) error {
	c := ambe3000.New(ambe3000.Config{Server: net.JoinHostPort(host, fmt.Sprint(port))})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		return err
	}
	pcm, err := c.Decode(ctx, vocoder.SilenceAMBE)
	if err == nil && pcm[80] != 1000 {
		err = fmt.Errorf("sample %d", pcm[80])
	}
	if err != nil {
		return err
	}
	_, coded, err := c.EncodeChecked(ctx, &pcm)
	if err == nil && !coded {
		err = errors.New("not coded")
	}
	return err
}

// The node's own client works with each encoder, from this machine and from
// another one.
func TestNodeAndOtherComputers(t *testing.T) {
	ip := outside(t)
	s := config.Default()
	s.Encoders[0].Port, s.Encoders[1].Port = freePort(t), freePort(t)
	ready(t, start(t, s, false))
	for i, host := range []string{"127.0.0.1", ip} { // each its own: one client keeps an encoder from the next
		if err := codes(t, host, s.Encoders[i].Port); err != nil {
			t.Errorf("%s: %v", s.Encoders[i].Name, err)
		}
	}
}

// Any program gets D-Star from the software encoder.
func TestDStar(t *testing.T) {
	s := config.Default()
	s.Encoders[0].Port, s.Encoders[1].Port = freePort(t), freePort(t)
	page := start(t, s, false)
	ready(t, page)
	conn, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", fmt.Sprint(s.Encoders[0].Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ask := func(p, start []byte) {
		t.Helper()
		if _, err := conn.Write(p); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 1024)
		n, err := conn.Read(buf)
		if err != nil || !bytes.HasPrefix(buf[:n], start) {
			t.Fatalf("% x answered % x (%v), want % x", p, buf[:n], err, start)
		}
	}
	ask(dv3k.New(dv3k.Control, append([]byte{dv3k.FieldRateP}, dv3k.RateDStar[:]...)...), dv3k.New(dv3k.Control, dv3k.FieldRateP, 0))
	voice := dv3k.New(dv3k.Channel, append([]byte{dv3k.FieldChannelData, 72}, ambe2400.Silence[:]...)...)
	speech := dv3k.New(dv3k.Speech, append([]byte{dv3k.FieldSpeechData, 160}, make([]byte, 320)...)...)
	ask(voice, speech[:6])
	for range 3 { // silence takes that long to be sent as such
		ask(speech, voice[:6])
	}
	ask(speech, voice)
	st, err := page.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if e := st.Encoders[0]; e.Refused || !strings.Contains(e.Rate, "D-Star") || e.Encoded != 4 || e.Decoded != 1 {
		t.Errorf("%+v", e)
	}
}

// The node does not use it: it has the same codec built in, so its client
// must take D-Star for refused, and ask the server for none.
func TestNodeKeepsItsDStar(t *testing.T) {
	s := config.Default()
	s.Encoders[0].Port, s.Encoders[1].Port = freePort(t), freePort(t)
	page := start(t, s, false)
	ready(t, page)
	c := ambe3000.New(ambe3000.Config{Server: net.JoinHostPort("127.0.0.1", fmt.Sprint(s.Encoders[0].Port))})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if c.DStarRefused() == nil {
		t.Error("the node would use it")
	}
	if _, err := c.DecodeDStar(ctx, [vocoder.DStarBytes]byte{}); !errors.Is(err, vocoder.ErrUnsupported) {
		t.Errorf("decode: %v", err)
	}
	if _, err := c.EncodeDStar(ctx, &[vocoder.PCMSamples]int16{}); !errors.Is(err, vocoder.ErrUnsupported) {
		t.Errorf("encode: %v", err)
	}
	if _, err := c.Decode(ctx, vocoder.SilenceAMBE); err != nil {
		t.Errorf("DMR after it: %v", err)
	}
	st, err := page.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if e := st.Encoders[0]; strings.Contains(e.Rate, "D-Star") || e.Encoded != 0 || e.Decoded != 1 {
		t.Errorf("%+v", e)
	}
}

func TestRefuses(t *testing.T) {
	s := config.Settings{Idle: 10, Encoders: []config.Encoder{{Name: "A", Type: config.Stick, Port: freePort(t), Device: "auto"}}}
	c := start(t, s, false)
	ctx := context.Background()
	// No looking for a stick next to a radio.
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		st, err := c.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(st.Encoders[0].Problem, "choose the port") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("%+v", st.Encoders)
		}
	}
	s.Encoders[0].Port = 80
	var invalid Invalid
	if _, err := c.Change(ctx, s); !errors.As(err, &invalid) || !strings.Contains(err.Error(), "UDP port") {
		t.Errorf("a bad port: %v", err)
	}
	if st, _ := c.Status(ctx); st.Settings.Encoders[0].Port == 80 {
		t.Error("the bad settings were taken")
	}
	if _, err := NewClient("/none").Status(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("no server: %v", err)
	}
}
