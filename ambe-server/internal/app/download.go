package app

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/w1jar/ambe-server/internal/md380"
	"github.com/w1jar/ambe-server/internal/softchip"
)

const (
	// repository is DVSwitch's package repository, and index its list of
	// packages. Any one with md380-emu will do: that is a program for a radio's
	// processor, and the same in all.
	repository = "https://dvswitch.org/DVSwitch_Repository/"
	index      = "dists/bookworm/hamradio/binary-amd64/Packages"

	program = "md380-emu" // the package, and the file in it

	maxDownload  = 64 << 20
	downloadWait = 15 * time.Minute
)

// Download is md380-emu taken from DVSwitch's package and run in this
// program. It needs no rights, and nothing else on the system.
type Download struct {
	dir  string
	from string // the repository

	mu       sync.Mutex
	progress Progress
	loaded   *md380.Firmware
	size     int64 // of the file it was loaded from
	time     time.Time
}

// NewDownload keeps md380-emu in dir. The user can also put it there.
func NewDownload(dir string) *Download { return &Download{dir: dir, from: repository} }

func (d *Download) file() string { return filepath.Join(d.dir, program) }

// load reads the file, if it has changed.
func (d *Download) load() (*md380.Firmware, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st, err := os.Stat(d.file())
	if errors.Is(err, os.ErrNotExist) {
		return nil, md380.ErrNotInstalled
	} else if err != nil {
		return nil, err
	}
	if d.loaded == nil || st.Size() != d.size || !st.ModTime().Equal(d.time) {
		fw, err := md380.LoadFirmware(d.file())
		if err != nil {
			return nil, fmt.Errorf("software vocoder: %s: %w", d.file(), err)
		}
		d.loaded, d.size, d.time = fw, st.Size(), st.ModTime()
	}
	return d.loaded, nil
}

// Installed implements Software.
func (d *Download) Installed() bool { _, err := d.load(); return err == nil }

// Unavailable implements Software.
func (d *Download) Unavailable() string { return "" }

// Open implements Software.
func (d *Download) Open() (softchip.Vocoder, error) {
	fw, err := d.load()
	if err != nil {
		return nil, err
	}
	return fw.NewCodec(), nil
}

// Progress implements Software.
func (d *Download) Progress() Progress { d.mu.Lock(); defer d.mu.Unlock(); return d.progress }

// say adds a line to the output, and sets the state.
func (d *Download) say(state, format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.progress.State = state
	d.progress.Output += fmt.Sprintf(format, args...) + "\n"
}

// Install implements Software.
func (d *Download) Install() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.progress.State == "running" {
		return nil
	}
	d.progress = Progress{State: "running"}
	go func() {
		if err := d.install(); err != nil {
			d.say("failed", "Failed: %v", err)
		} else {
			d.say("done", "Done.")
		}
	}()
	return nil
}

func (d *Download) install() error {
	ctx, cancel := context.WithTimeout(context.Background(), downloadWait)
	defer cancel()
	d.say("running", "Looking for %s at %s", program, d.from)
	list, err := get(ctx, d.from+index)
	if err != nil {
		return err
	}
	name, sum, err := find(list)
	if err != nil {
		return err
	}
	d.say("running", "Downloading %s", path.Base(name))
	deb, err := get(ctx, d.from+name)
	if err != nil {
		return err
	}
	if got := sha256.Sum256(deb); hex.EncodeToString(got[:]) != sum {
		return errors.New("the download is damaged")
	}
	b, err := unpack(deb)
	if err != nil {
		return fmt.Errorf("%s: %w", path.Base(name), err)
	}

	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(d.dir, "."+program+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	// This knows the file by its checksum, so it does not matter who sent it.
	if _, err := md380.LoadFirmware(f.Name()); err != nil {
		return err
	}
	return os.Rename(f.Name(), d.file())
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return readAll(res.Body)
}

func readAll(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
	if err == nil && len(b) > maxDownload {
		err = errors.New("it is far too large")
	}
	return b, err
}

// find gets the file of md380-emu and its SHA-256 from a list of packages.
func find(list []byte) (file, sum string, err error) {
	for stanza := range strings.SplitSeq(strings.ReplaceAll(string(list), "\r\n", "\n"), "\n\n") {
		fields := map[string]string{}
		for line := range strings.Lines(stanza) {
			key, value, _ := strings.Cut(line, ":")
			fields[key] = strings.TrimSpace(value)
		}
		if fields["Package"] == program && fields["Filename"] != "" {
			return fields["Filename"], fields["SHA256"], nil
		}
	}
	return "", "", fmt.Errorf("%s is not there any more", program)
}

// unpack gets the program out of a Debian package: an ar archive with a tar
// archive in it.
func unpack(deb []byte) ([]byte, error) {
	r := bytes.NewReader(deb)
	const magic = "!<arch>\n"
	head := make([]byte, 60)
	if _, err := io.ReadFull(r, head[:len(magic)]); err != nil || string(head[:len(magic)]) != magic {
		return nil, errors.New("not a Debian package")
	}
	for {
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, errors.New("not a Debian package with files")
		}
		name := strings.TrimRight(string(head[:16]), " /")
		size, err := strconv.ParseInt(strings.TrimSpace(string(head[48:58])), 10, 64)
		if err != nil || size < 0 {
			return nil, errors.New("a damaged Debian package")
		}
		if kind, ok := strings.CutPrefix(name, "data.tar"); ok {
			return untar(kind, io.LimitReader(r, size))
		}
		if _, err := r.Seek(size+size%2, io.SeekCurrent); err != nil {
			return nil, err
		}
	}
}

func untar(kind string, r io.Reader) ([]byte, error) {
	var err error
	switch kind {
	case "":
	case ".gz":
		r, err = gzip.NewReader(r)
	case ".xz":
		r, err = xz.NewReader(bufio.NewReader(r))
	default:
		err = fmt.Errorf("it is packed in a way that is not known here (%s)", kind)
	}
	if err != nil {
		return nil, err
	}
	for t := tar.NewReader(r); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s is not in it", program)
		} else if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && path.Base(h.Name) == program {
			return readAll(t)
		}
	}
}
