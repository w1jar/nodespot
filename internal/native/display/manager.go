package display

import (
	"context"
	"sync"
)

// Manager runs the two kinds of display and reports the one that is chosen.
// The settings pick the kind live: the other kind stays idle (and releases
// its port or bus).
type Manager struct {
	src     Source
	OLED    *Runner
	Nextion *NextionRunner
}

// NewManager returns a manager reading src. modem gives the MMDVM driver's
// serial passthrough for a Nextion screen on the hat's port (nil, or a nil
// result, without an MMDVM radio).
func NewManager(src Source, modem func() ModemSerial) *Manager {
	return &Manager{src: src, OLED: NewRunner(src), Nextion: NewNextionRunner(src, modem)}
}

// Run drives both until ctx is done.
func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); m.OLED.Run(ctx) }()
	go func() { defer wg.Done(); m.Nextion.Run(ctx) }()
	wg.Wait()
}

// Status is the status of the chosen kind of display.
func (m *Manager) Status() Status {
	if m.src.Config().Type == TypeNextion {
		return m.Nextion.Status()
	}
	return m.OLED.Status()
}

// Test shows the test picture on the chosen kind of display.
func (m *Manager) Test() error {
	if m.src.Config().Type == TypeNextion {
		return m.Nextion.Test()
	}
	return m.OLED.Test()
}
