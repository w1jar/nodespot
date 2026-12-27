package md380

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"

	"github.com/w1jar/ambe-server/internal/ambe2"
	"github.com/w1jar/ambe-server/internal/softchip"
	"github.com/w1jar/ambe-server/internal/thumb"
)

// firmwareSum is the SHA-256 of the radio's ROM and RAM in md380-emu. What is
// below is only right for these. All of DVSwitch's packages have them: amd64,
// arm64 and armhf, 2020 to 2024.
const firmwareSum = "63e2838be4b88952c293eebf456de0f8038508021cc01fa4a20bcff9c8fe8213"

// Functions of the firmware, and the memory they work with. md380-emu calls
// them in the same way, on 80 samples (half a voice frame) at a time.
const (
	romAddr = 0x0800c000
	ramAddr = 0x20000000

	encodeAddr  = 0x08050d90 // (bits, 0, samples, 80, 0x1840, half, 0x2000, state)
	encodeState = 0x2000c730
	encodePCM   = 0x2000de82
	encodeBits  = 0x2000dfc6

	decodeAddr  = 0x08051248 // (samples, 80, bits, 0, 0, half, state)
	decodeState = 0x20011224
	decodePCM   = 0x20011aa8
	decodeBits  = 0x20011c8e

	halfBytes = softchip.Samples // of 80 samples
	voiceBits = 49               // a halfword each

	// A call takes some 40,000 branches. This many take about a second.
	branches = 50_000_000
)

// Firmware is the firmware of an MD-380 radio, taken from md380-emu. Its
// vocoder runs in this program (see package thumb), on any system: neither
// qemu nor what else is in md380-emu is needed.
type Firmware struct{ rom, ram []byte }

var errFirmware = errors.New("this is not the md380-emu that the server knows")

// LoadFirmware reads the program md380-emu at path.
func LoadFirmware(path string) (*Firmware, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	f, err := elf.NewFile(file)
	if err != nil {
		return nil, errFirmware
	}
	fw := &Firmware{rom: make([]byte, romAddr-thumb.ROMBase)}
	sum := sha256.New()
	for _, s := range []struct {
		name string
		addr uint64
		to   *[]byte
	}{{".firmware", romAddr, &fw.rom}, {".sram", ramAddr, &fw.ram}} {
		section := f.Section(s.name)
		if section == nil || section.Addr != s.addr {
			return nil, errFirmware
		}
		b, err := section.Data()
		if err != nil {
			return nil, err
		}
		sum.Write(b)
		*s.to = append(*s.to, b...)
	}
	if hex.EncodeToString(sum.Sum(nil)) != firmwareSum {
		return nil, errFirmware
	}
	return fw, nil
}

// Codec is a running vocoder: one encoder and one decoder. It is for one
// goroutine at a time. It implements softchip.Vocoder.
type Codec struct{ m *thumb.Machine }

// Close does nothing: there is nothing to end.
func (c *Codec) Close() error { return nil }

// Over is never closed: a Codec does not end by itself.
func (c *Codec) Over() <-chan struct{} { return nil }

// Err is for vocoders that end by themselves.
func (c *Codec) Err() error { return nil }

// NewCodec starts a vocoder.
func (fw *Firmware) NewCodec() *Codec { return &Codec{thumb.New(fw.rom, fw.ram)} }

// Encode codes a voice frame.
func (c *Codec) Encode(pcm *softchip.PCM) (f ambe2.Frame, err error) {
	bits := c.m.RAM(encodeBits, 2*voiceBits)
	clear(bits)
	in := c.m.RAM(encodePCM, 2*halfBytes)
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(in[2*i:], uint16(v))
	}
	for half := range uint32(2) {
		if err := c.m.Call(encodeAddr, branches, encodeBits, 0, encodePCM+half*halfBytes, halfBytes/2, 0x1840, half, 0x2000, encodeState); err != nil {
			return f, err
		}
	}
	for i := range voiceBits {
		f[i/8] |= bits[2*i] & 1 << (7 - i%8)
	}
	return f, nil
}

// Decode decodes a voice frame.
func (c *Codec) Decode(f ambe2.Frame) (*softchip.PCM, error) {
	bits := c.m.RAM(decodeBits, 2*voiceBits)
	for i := range voiceBits {
		bits[2*i], bits[2*i+1] = f[i/8]>>(7-i%8)&1, 0
	}
	for half := range uint32(2) {
		if err := c.m.Call(decodeAddr, branches, decodePCM+half*halfBytes, halfBytes/2, decodeBits, 0, 0, half, decodeState); err != nil {
			return nil, err
		}
	}
	pcm := new(softchip.PCM)
	out := c.m.RAM(decodePCM, 2*halfBytes)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(out[2*i:]))
	}
	return pcm, nil
}
