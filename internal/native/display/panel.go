package display

import (
	"errors"
	"fmt"
)

// Controller names.
const (
	SSD1306 = "ssd1306"
	SH1106  = "sh1106"
)

// Control bytes that start an I2C transfer: Co=0, D/C#=0 for commands, and
// Co=0, D/C#=1 for display data.
const (
	ctrlCommand = 0x00
	ctrlData    = 0x40
	// maxChunk is the most bytes put in one write, control byte included
	// (the Linux i2c-dev limit is 8192, but small adapters and long wires
	// like short transfers).
	maxChunk = 32
)

// Contrast values for the brightness choices, and the very low one used by
// the idle dim.
const (
	ContrastLow    = 0x10
	ContrastMedium = 0x7f
	ContrastHigh   = 0xff
	ContrastDim    = 0x01
)

// Options is what a Panel needs to know about the hardware.
type Options struct {
	Controller string // SSD1306 or SH1106
	Rotate180  bool
	Invert     bool
	Contrast   uint8
}

// Panel drives one controller over a Bus. It keeps the last frame it sent
// and writes only the pages that changed. It is not safe for concurrent use.
type Panel struct {
	bus  Bus
	opt  Options
	last Frame
	sent bool // last is valid (the panel holds that picture)
}

// NewPanel returns a Panel on bus; call Init before Show.
func NewPanel(bus Bus, opt Options) (*Panel, error) {
	if opt.Controller != SSD1306 && opt.Controller != SH1106 {
		return nil, fmt.Errorf("unknown display controller %q", opt.Controller)
	}
	return &Panel{bus: bus, opt: opt}, nil
}

// cmd sends commands in one transfer.
func (p *Panel) cmd(c ...byte) error {
	if p.bus == nil {
		return ErrClosed
	}
	return p.bus.Write(append([]byte{ctrlCommand}, c...))
}

// colOffset is the first column of the controller's RAM the glass uses:
// the SH1106 has 132 columns with the 128 pixel glass on columns 2 to 129.
func (p *Panel) colOffset() int {
	if p.opt.Controller == SH1106 {
		return 2
	}
	return 0
}

func (p *Panel) orientation() []byte {
	if p.opt.Rotate180 {
		return []byte{0xa0, 0xc0} // segment remap off, COM scan normal
	}
	return []byte{0xa1, 0xc8} // segment remap on, COM scan reversed
}

func (p *Panel) invertCmd() byte {
	if p.opt.Invert {
		return 0xa7
	}
	return 0xa6
}

// Init resets the controller's settings and switches the display on. The
// picture memory is cleared too, so nothing random shows.
func (p *Panel) Init() error {
	c := []byte{
		0xae,       // display off
		0xd5, 0x80, // clock divide ratio and oscillator frequency
		0xa8, 0x3f, // multiplex ratio: 64 rows
		0xd3, 0x00, // display offset 0
		0x40, // start line 0
	}
	if p.opt.Controller == SSD1306 {
		c = append(c,
			0x8d, 0x14, // charge pump on
			0x20, 0x02, // page addressing mode
		)
	}
	c = append(c, p.orientation()...)
	c = append(c,
		0xda, 0x12, // COM pins: alternative, no left/right remap
		0x81, p.opt.Contrast, // contrast
		0xd9, 0xf1, // pre-charge period
		0xdb, 0x40, // VCOMH deselect level
		0xa4, // follow RAM, not all pixels on
		p.invertCmd(),
	)
	// At most 25 bytes: one transfer.
	if err := p.cmd(c...); err != nil {
		return err
	}
	p.sent = false
	var blank Frame
	if err := p.Show(&blank); err != nil {
		return err
	}
	return p.cmd(0xaf) // display on
}

// writePage sends one page of the frame.
func (p *Panel) writePage(page int, row []byte) error {
	col := p.colOffset()
	if err := p.cmd(0xb0+byte(page), byte(col&0x0f), 0x10|byte(col>>4)); err != nil {
		return err
	}
	if p.bus == nil {
		return ErrClosed
	}
	const per = maxChunk - 1
	for i := 0; i < len(row); i += per {
		end := min(i+per, len(row))
		buf := make([]byte, 0, maxChunk)
		buf = append(buf, ctrlData)
		buf = append(buf, row[i:end]...)
		if err := p.bus.Write(buf); err != nil {
			return err
		}
	}
	return nil
}

// Show draws f. Only the pages that differ from the last picture are sent,
// and nothing at all when the whole frame is unchanged.
func (p *Panel) Show(f *Frame) error {
	for page := 0; page < Pages; page++ {
		lo, hi := page*Width, (page+1)*Width
		if p.sent && string(f[lo:hi]) == string(p.last[lo:hi]) {
			continue
		}
		if err := p.writePage(page, f[lo:hi]); err != nil {
			p.sent = false // unknown state: resend everything next time
			return err
		}
		copy(p.last[lo:hi], f[lo:hi])
	}
	p.sent = true
	return nil
}

// SetPower switches the display on or off (the picture stays in memory).
func (p *Panel) SetPower(on bool) error {
	if on {
		return p.cmd(0xaf)
	}
	return p.cmd(0xae)
}

// SetContrast sets the brightness (0x81).
func (p *Panel) SetContrast(v uint8) error {
	p.opt.Contrast = v
	return p.cmd(0x81, v)
}

// SetInvert shows the picture inverted or normal.
func (p *Panel) SetInvert(on bool) error {
	p.opt.Invert = on
	return p.cmd(p.invertCmd())
}

// SetRotate turns the picture by 180 degrees or back. The picture in the
// controller's memory is resent, since the column order changes.
func (p *Panel) SetRotate(on bool) error {
	p.opt.Rotate180 = on
	if err := p.cmd(p.orientation()...); err != nil {
		return err
	}
	p.sent = false
	return nil
}

// Options returns the settings the panel currently runs with.
func (p *Panel) Options() Options { return p.opt }

// Off switches the display off and closes the bus. It is safe to call twice.
func (p *Panel) Off() error {
	if p.bus == nil {
		return nil
	}
	err := p.cmd(0xae)
	if cerr := p.bus.Close(); err == nil {
		err = cerr
	}
	p.bus = nil
	return err
}

// ErrClosed is returned by a Panel that was closed with Off.
var ErrClosed = errors.New("display closed")
