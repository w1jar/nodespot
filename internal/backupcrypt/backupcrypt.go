// Package backupcrypt encrypts and decrypts nodespot backup archives with a
// password (docs/BACKUP.md "Encrypted backups").
//
// Format (version 1), all integers big-endian:
//
//	magic    7 bytes  "NSBKENC"
//	version  1 byte   '1'
//	logN     1 byte   scrypt cost, N = 1<<logN
//	r        1 byte   scrypt block size
//	p        1 byte   scrypt parallelism
//	salt    16 bytes  random
//	nonce    7 bytes  random nonce prefix
//	check   16 bytes  password check: bytes 32..48 of the scrypt output
//	chunks            AES-256-GCM, key = bytes 0..32 of the scrypt output
//
// The plaintext is cut into chunks of 64 KiB; every chunk but the last is
// exactly that long and the last one is shorter (empty when the plaintext is a
// multiple of 64 KiB), so a reader knows the last chunk by its length. The
// nonce of chunk i is prefix || uint32(i) || last, where last is 1 for the
// final chunk and 0 otherwise (the STREAM construction), and the header (50
// bytes) is the additional data of every chunk. Reordered, dropped, truncated
// or appended chunks and any change to the header fail authentication.
package backupcrypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"golang.org/x/crypto/scrypt"
)

const (
	// Magic starts every encrypted backup; Version follows it.
	Magic   = "NSBKENC"
	Version = '1'
	// HeaderSize is the length of the version 1 header.
	HeaderSize = 7 + 1 + 3 + saltSize + prefixSize + checkSize
	// ChunkSize is the plaintext length of every chunk but the last.
	ChunkSize = 64 << 10
	// Overhead is the GCM tag added to every chunk.
	Overhead = 16

	saltSize   = 16
	prefixSize = 7
	checkSize  = 16
	keySize    = 32

	// Defaults for new backups: 32 MiB of memory.
	defaultLogN = 15
	defaultR    = 8
	defaultP    = 1
	// maxMem bounds the scrypt memory (128*r*N bytes) a header may ask for.
	maxMem = 256 << 20
	// maxChunks keeps the 32-bit chunk counter from wrapping.
	maxChunks = math.MaxUint32
)

var (
	// ErrBadPassword: the password does not open this backup.
	ErrBadPassword = errors.New("backupcrypt: wrong password")
	// ErrNotEncrypted: the data does not start with the magic.
	ErrNotEncrypted = errors.New("backupcrypt: not an encrypted backup")
	// ErrUnsupportedVersion: a newer format; update nodespot.
	ErrUnsupportedVersion = errors.New("backupcrypt: unsupported encryption format version")
	// ErrBadHeader: the header is short or its parameters are out of range.
	ErrBadHeader = errors.New("backupcrypt: damaged header")
	// ErrCorrupt: a chunk failed authentication, or the stream was cut short
	// or extended.
	ErrCorrupt = errors.New("backupcrypt: the encrypted backup is damaged or incomplete")
)

// IsEncrypted reports whether b (at least the first 7 bytes of a file) starts
// with the magic of an encrypted backup, whatever its version.
func IsEncrypted(b []byte) bool { return bytes.HasPrefix(b, []byte(Magic)) }

// EncryptedSize is the length of the encryption of n plaintext bytes.
func EncryptedSize(n int64) int64 {
	return HeaderSize + n + (n/ChunkSize+1)*Overhead
}

type params struct{ logN, r, p uint8 }

func (pr params) valid() bool {
	if pr.logN < 10 || pr.logN > 20 || pr.r == 0 || pr.p == 0 || pr.p > 4 {
		return false
	}
	return 128*uint64(pr.r)<<pr.logN <= maxMem
}

func deriveKey(password string, salt []byte, pr params) (key, check []byte, err error) {
	out, err := scrypt.Key([]byte(password), salt, 1<<pr.logN, int(pr.r), int(pr.p), keySize+checkSize)
	if err != nil {
		return nil, nil, err
	}
	return out[:keySize], out[keySize:], nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

type stream struct {
	aead   cipher.AEAD
	header []byte
	nonce  [12]byte
	n      uint64
}

func (s *stream) setNonce(last bool) {
	binary.BigEndian.PutUint32(s.nonce[prefixSize:], uint32(s.n))
	s.nonce[11] = 0
	if last {
		s.nonce[11] = 1
	}
}

// ---------------------------------------------------------------- encrypt

type writer struct {
	stream
	w      io.Writer
	buf    []byte
	out    []byte
	err    error
	closed bool
}

// Encrypt returns a writer that encrypts everything written to it with
// password and writes the result to w. Close writes the final chunk; it does
// not close w. Nothing is written to w before the first chunk is sealed.
func Encrypt(w io.Writer, password string) (io.WriteCloser, error) {
	return encryptWith(w, password, params{defaultLogN, defaultR, defaultP})
}

func encryptWith(w io.Writer, password string, pr params) (io.WriteCloser, error) {
	hdr := make([]byte, HeaderSize)
	copy(hdr, Magic)
	hdr[7] = Version
	hdr[8], hdr[9], hdr[10] = pr.logN, pr.r, pr.p
	salt := hdr[11 : 11+saltSize]
	prefix := hdr[11+saltSize : 11+saltSize+prefixSize]
	if _, err := rand.Read(hdr[11 : 11+saltSize+prefixSize]); err != nil {
		return nil, err
	}
	key, check, err := deriveKey(password, salt, pr)
	if err != nil {
		return nil, err
	}
	copy(hdr[11+saltSize+prefixSize:], check)
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	ew := &writer{stream: stream{aead: aead, header: hdr}, w: w,
		buf: make([]byte, 0, ChunkSize), out: make([]byte, 0, ChunkSize+Overhead)}
	copy(ew.nonce[:], prefix)
	return ew, nil
}

func (ew *writer) seal(last bool) error {
	if ew.n == 0 {
		if _, err := ew.w.Write(ew.header); err != nil {
			return err
		}
	}
	if ew.n >= maxChunks {
		return errors.New("backupcrypt: too much data")
	}
	ew.setNonce(last)
	ew.out = ew.aead.Seal(ew.out[:0], ew.nonce[:], ew.buf, ew.header)
	ew.n++
	ew.buf = ew.buf[:0]
	_, err := ew.w.Write(ew.out)
	return err
}

func (ew *writer) Write(p []byte) (int, error) {
	if ew.err != nil {
		return 0, ew.err
	}
	if ew.closed {
		return 0, errors.New("backupcrypt: write after close")
	}
	n := 0
	for len(p) > 0 {
		// A full buffer is sealed only once more data follows, so that the
		// last chunk is always shorter than ChunkSize.
		if len(ew.buf) == ChunkSize {
			if ew.err = ew.seal(false); ew.err != nil {
				return n, ew.err
			}
		}
		k := copy(ew.buf[len(ew.buf):ChunkSize], p)
		ew.buf = ew.buf[:len(ew.buf)+k]
		p = p[k:]
		n += k
	}
	return n, nil
}

func (ew *writer) Close() error {
	if ew.err != nil {
		return ew.err
	}
	if ew.closed {
		return nil
	}
	ew.closed = true
	if len(ew.buf) == ChunkSize {
		if ew.err = ew.seal(false); ew.err != nil {
			return ew.err
		}
	}
	ew.err = ew.seal(true)
	return ew.err
}

// ---------------------------------------------------------------- decrypt

type reader struct {
	stream
	r     io.Reader
	in    []byte
	plain []byte
	out   []byte
	done  bool
	err   error
}

// Decrypt reads the header from r, checks password and returns a reader of
// the plaintext. A wrong password is ErrBadPassword before any chunk is read.
// The reader returns io.EOF only after the authenticated final chunk; damage,
// truncation or trailing data is ErrCorrupt.
func Decrypt(r io.Reader, password string) (io.Reader, error) {
	hdr := make([]byte, HeaderSize)
	if n, err := io.ReadFull(r, hdr[:8]); err != nil {
		if IsEncrypted(hdr[:n]) {
			return nil, ErrBadHeader
		}
		return nil, ErrNotEncrypted
	}
	if !IsEncrypted(hdr) {
		return nil, ErrNotEncrypted
	}
	if hdr[7] != Version {
		return nil, ErrUnsupportedVersion
	}
	if _, err := io.ReadFull(r, hdr[8:]); err != nil {
		return nil, ErrBadHeader
	}
	pr := params{hdr[8], hdr[9], hdr[10]}
	if !pr.valid() {
		return nil, ErrBadHeader
	}
	key, check, err := deriveKey(password, hdr[11:11+saltSize], pr)
	if err != nil {
		return nil, fmt.Errorf("backupcrypt: %w", err)
	}
	if subtle.ConstantTimeCompare(check, hdr[11+saltSize+prefixSize:]) != 1 {
		return nil, ErrBadPassword
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	dr := &reader{stream: stream{aead: aead, header: hdr}, r: r,
		in: make([]byte, ChunkSize+Overhead), plain: make([]byte, 0, ChunkSize)}
	copy(dr.nonce[:], hdr[11+saltSize:11+saltSize+prefixSize])
	return dr, nil
}

func (dr *reader) next() error {
	n, err := io.ReadFull(dr.r, dr.in)
	last := false
	switch {
	case err == nil:
	case errors.Is(err, io.ErrUnexpectedEOF):
		last = true
	case errors.Is(err, io.EOF):
		return ErrCorrupt // the final chunk is missing
	default:
		return err
	}
	if n < Overhead || dr.n >= maxChunks {
		return ErrCorrupt
	}
	dr.setNonce(last)
	out, oerr := dr.aead.Open(dr.plain[:0], dr.nonce[:], dr.in[:n], dr.header)
	if oerr != nil {
		return ErrCorrupt
	}
	dr.n++
	dr.out = out
	dr.done = last
	return nil
}

func (dr *reader) Read(p []byte) (int, error) {
	for len(dr.out) == 0 {
		if dr.err != nil {
			return 0, dr.err
		}
		if dr.done {
			return 0, io.EOF
		}
		if dr.err = dr.next(); dr.err != nil {
			return 0, dr.err
		}
	}
	k := copy(p, dr.out)
	dr.out = dr.out[k:]
	return k, nil
}
