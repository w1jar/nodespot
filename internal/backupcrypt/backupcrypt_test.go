package backupcrypt

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"
)

var fast = params{10, 8, 1}

func seal(t *testing.T, plain []byte, pw string) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := encryptWith(&b, pw, fast)
	if err != nil {
		t.Fatal(err)
	}
	// odd write sizes cross chunk boundaries
	for p := plain; len(p) > 0; {
		k := min(len(p), 10007)
		if _, err := w.Write(p[:k]); err != nil {
			t.Fatal(err)
		}
		p = p[k:]
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if int64(b.Len()) != EncryptedSize(int64(len(plain))) {
		t.Fatalf("size %d, EncryptedSize says %d", b.Len(), EncryptedSize(int64(len(plain))))
	}
	return b.Bytes()
}

func open(enc []byte, pw string) ([]byte, error) {
	r, err := Decrypt(bytes.NewReader(enc), pw)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 1, 100, ChunkSize - 1, ChunkSize, ChunkSize + 1, 3*ChunkSize + 17, 4 * ChunkSize} {
		plain := randBytes(n)
		enc := seal(t, plain, "s3cret pässword")
		if !IsEncrypted(enc) {
			t.Fatalf("%d: no magic", n)
		}
		got, err := open(enc, "s3cret pässword")
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: err %v, equal %v", n, err, bytes.Equal(got, plain))
		}
	}
}

func TestDefaultParams(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	w, err := Encrypt(&b, "pw")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "hello")
	w.Close()
	enc := b.Bytes()
	if enc[8] != defaultLogN || enc[9] != defaultR || enc[10] != defaultP {
		t.Fatalf("params %v", enc[8:11])
	}
	got, err := open(enc, "pw")
	if err != nil || string(got) != "hello" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := open(enc, "pW"); !errors.Is(err, ErrBadPassword) {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestWrongPassword(t *testing.T) {
	t.Parallel()
	enc := seal(t, randBytes(2*ChunkSize), "right")
	for _, pw := range []string{"wrong", "", "right "} {
		if _, err := Decrypt(bytes.NewReader(enc), pw); !errors.Is(err, ErrBadPassword) {
			t.Fatalf("%q: %v", pw, err)
		}
	}
}

func TestTampering(t *testing.T) {
	t.Parallel()
	plain := randBytes(3*ChunkSize + 100)
	enc := seal(t, plain, "pw")
	one := ChunkSize + Overhead
	for _, pos := range []int{HeaderSize, HeaderSize + 5000, HeaderSize + one + 7, len(enc) - 1} {
		bad := bytes.Clone(enc)
		bad[pos] ^= 0x01
		if _, err := open(bad, "pw"); !errors.Is(err, ErrCorrupt) {
			t.Errorf("flip at %d: %v", pos, err)
		}
	}
	// header fields are bound: a changed salt or check fails the password, a
	// changed nonce prefix fails the chunks
	bad := bytes.Clone(enc)
	bad[12] ^= 1
	if _, err := open(bad, "pw"); !errors.Is(err, ErrBadPassword) {
		t.Errorf("salt: %v", err)
	}
	bad = bytes.Clone(enc)
	bad[11+saltSize] ^= 1
	if _, err := open(bad, "pw"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("nonce prefix: %v", err)
	}
}

func TestTruncationAndExtension(t *testing.T) {
	t.Parallel()
	plain := randBytes(2*ChunkSize + 10)
	enc := seal(t, plain, "pw")
	one := ChunkSize + Overhead
	for _, n := range []int{HeaderSize, HeaderSize + 10, HeaderSize + one, HeaderSize + 2*one, len(enc) - 1} {
		got, err := open(enc[:n], "pw")
		if !errors.Is(err, ErrCorrupt) {
			t.Errorf("cut at %d: %v (%d bytes)", n, err, len(got))
		}
	}
	if _, err := open(append(bytes.Clone(enc), 0), "pw"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("trailing byte: %v", err)
	}
	// exact multiple: the empty final chunk must not be droppable
	enc2 := seal(t, randBytes(2*ChunkSize), "pw")
	if _, err := open(enc2[:len(enc2)-Overhead], "pw"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("dropped empty final chunk: %v", err)
	}
	// header cut short
	for _, n := range []int{8, 20, HeaderSize - 1} {
		if _, err := Decrypt(bytes.NewReader(enc[:n]), "pw"); !errors.Is(err, ErrBadHeader) {
			t.Errorf("header cut at %d: %v", n, err)
		}
	}
}

func TestSwappedChunks(t *testing.T) {
	t.Parallel()
	plain := randBytes(3*ChunkSize + 5)
	enc := seal(t, plain, "pw")
	one := ChunkSize + Overhead
	c0 := HeaderSize
	bad := bytes.Clone(enc)
	copy(bad[c0:c0+one], enc[c0+one:c0+2*one])
	copy(bad[c0+one:c0+2*one], enc[c0:c0+one])
	if _, err := open(bad, "pw"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("swapped: %v", err)
	}
	// dropping a middle chunk
	bad = append(bytes.Clone(enc[:c0+one]), enc[c0+2*one:]...)
	if _, err := open(bad, "pw"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("dropped: %v", err)
	}
	// chunks from another file with the same password do not fit
	other := seal(t, plain, "pw")
	bad = bytes.Clone(enc)
	copy(bad[c0:c0+one], other[c0:c0+one])
	if _, err := open(bad, "pw"); err == nil {
		t.Fatal("spliced chunk accepted")
	}
}

func TestHeaderVersionAndParams(t *testing.T) {
	t.Parallel()
	enc := seal(t, []byte("x"), "pw")
	bad := bytes.Clone(enc)
	bad[7] = '2'
	if _, err := open(bad, "pw"); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("version: %v", err)
	}
	if !IsEncrypted(bad) {
		t.Fatal("a newer version must still be recognised as encrypted")
	}
	for _, p := range [][3]byte{{9, 8, 1}, {21, 8, 1}, {20, 8, 1}, {15, 0, 1}, {15, 8, 0}, {15, 8, 5}} {
		bad := bytes.Clone(enc)
		copy(bad[8:11], p[:])
		if _, err := open(bad, "pw"); !errors.Is(err, ErrBadHeader) {
			t.Errorf("params %v: %v", p, err)
		}
	}
	for _, in := range [][]byte{nil, []byte("NSBK"), []byte("\x1f\x8b\x08\x00 gzip data here...")} {
		if _, err := Decrypt(bytes.NewReader(in), "pw"); !errors.Is(err, ErrNotEncrypted) {
			t.Errorf("%q: %v", in, err)
		}
		if IsEncrypted(in) {
			t.Errorf("%q: IsEncrypted", in)
		}
	}
}
