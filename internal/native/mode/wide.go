package mode

import "github.com/w1jar/nodespot/internal/native/audio"

// WideMode is a mode whose link can carry audio at 48 kHz (AllStar with Opus,
// docs/OPUS.md). What it receives has both sides of an [audio.Sound].
type WideMode interface {
	// WideTx reports whether the link now sends what SendSound gives it at
	// 48 kHz. Without it the 8 kHz side is sent.
	WideTx() bool
	// SendSound is Send with both sides.
	SendSound(s audio.Sound)
}

// SendSound gives m one frame, with its 48 kHz side when m can use it.
func SendSound(m Mode, s audio.Sound) {
	if w, ok := m.(WideMode); ok {
		w.SendSound(s)
		return
	}
	m.Send(s.PCM)
}
