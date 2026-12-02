package display

// The panel is 128 by 64 pixels, one bit each, in eight pages of 128 bytes:
// byte x of page p holds the column x of rows 8p to 8p+7, bit 0 on top. That
// is how both controllers take their data, so a Frame is sent as it is.
const (
	Width  = 128
	Height = 64
	Pages  = Height / 8
)

// Frame is a 128x64 one-bit framebuffer.
type Frame [Pages * Width]byte

// Clear turns every pixel off.
func (f *Frame) Clear() { *f = Frame{} }

// Set turns the pixel at (x, y) on or off; a point outside the panel is ignored.
func (f *Frame) Set(x, y int, on bool) {
	if x < 0 || x >= Width || y < 0 || y >= Height {
		return
	}
	i, bit := (y>>3)*Width+x, byte(1)<<(y&7)
	if on {
		f[i] |= bit
	} else {
		f[i] &^= bit
	}
}

// Get reports whether the pixel at (x, y) is on.
func (f *Frame) Get(x, y int) bool {
	if x < 0 || x >= Width || y < 0 || y >= Height {
		return false
	}
	return f[(y>>3)*Width+x]&(1<<(y&7)) != 0
}

// Fill sets a w by h rectangle with its top left corner at (x, y).
func (f *Frame) Fill(x, y, w, h int, on bool) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			f.Set(i, j, on)
		}
	}
}

// Rect draws the outline of a w by h rectangle, one pixel wide.
func (f *Frame) Rect(x, y, w, h int, on bool) {
	if w <= 0 || h <= 0 {
		return
	}
	f.Fill(x, y, w, 1, on)
	f.Fill(x, y+h-1, w, 1, on)
	f.Fill(x, y, 1, h, on)
	f.Fill(x+w-1, y, 1, h, on)
}

// TextWidth is the width in pixels of s at the given scale, without the
// space after its last character.
func TextWidth(s string, scale int) int {
	n := len([]rune(s))
	if n == 0 || scale < 1 {
		return 0
	}
	return n*CellW*scale - scale
}

// Text draws s with its top left corner at (x, y). Each font pixel becomes a
// scale by scale square (1 is 6x8 cells, 2 is 12x16). Text running off the
// right edge is clipped. It returns the x just after the text.
func (f *Frame) Text(x, y int, s string, scale int, on bool) int {
	if scale < 1 {
		scale = 1
	}
	for _, r := range s {
		g := glyph(r)
		for row := 0; row < glyphH; row++ {
			bits := g[row]
			for col := 0; col < glyphW; col++ {
				if bits&(1<<(glyphW-1-col)) != 0 {
					f.Fill(x+col*scale, y+row*scale, scale, scale, on)
				}
			}
		}
		x += CellW * scale
		if x >= Width {
			break
		}
	}
	return x
}

// Fit shortens s to at most max characters, ending in a dot when it was cut.
func Fit(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max < 2 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "."
}
