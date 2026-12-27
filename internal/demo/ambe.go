package demo

import (
	"context"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/ambeserver/server"
)

// Ambe is an AMBE server whose encoders all work. It opens no port.
type Ambe struct {
	mu  sync.Mutex
	set *config.Settings
}

func (a *Ambe) Status(context.Context) (app.Status, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.set == nil {
		s := config.Default()
		a.set = &s
	}
	st := app.Status{
		Version: "demo", Uptime: int64((26 * time.Hour).Seconds()), Settings: *a.set, Software: true,
		Devices: []devices.Port{{Path: "/dev/serial/by-id/usb-FTDI_FT230X_Basic_UART_DEMO0001-if00-port0", Name: "FT230X Basic UART (DEMO0001)", Stick: true}},
		Log:     []app.Line{},
	}
	for _, e := range a.set.Encoders {
		st.Encoders = append(st.Encoders, server.Status{Name: e.Name, Channel: 1, Channels: 1, Port: e.Port,
			Software: e.Type == config.Software, Ready: true, Device: e.Device})
	}
	return st, nil
}

func (a *Ambe) Change(ctx context.Context, s config.Settings) (app.Status, error) {
	if err := s.Check(); err != nil {
		return app.Status{}, control.Invalid{Reason: err.Error()}
	}
	a.mu.Lock()
	a.set = &s
	a.mu.Unlock()
	return a.Status(ctx)
}
