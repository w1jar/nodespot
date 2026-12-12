package helper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/config"
)

// Dev builds (update-dev): the helper itself fetches the signed index of dev
// builds from the [updates] url, verifies it, and installs the deb of one
// commit. Nothing but the commit hex comes from the client.

// DevRequest is the argument of update-dev (field "dev").
type DevRequest struct {
	// Commit is a unique prefix (7 to 40 lowercase hex characters) of the
	// commit of a published dev build.
	Commit string `json:"commit"`
}

const (
	// DefaultDevKeyring is the apt signing key's public keyring on a node.
	DefaultDevKeyring = "/usr/share/keyrings/nodespot-archive-keyring.gpg"
	// DefaultDevCacheDir is the root-only directory a dev deb is downloaded to.
	DefaultDevCacheDir = "/var/cache/nodespot-helper/dev"

	devIndexMax = 256 << 10
	devDebMax   = 64 << 20
	devSigMax   = 8 << 10
	// devCallTimeout bounds one update-dev request (downloads on a Pi).
	devCallTimeout = 10 * time.Minute
	devIndexTime   = 30 * time.Second
)

var (
	devCommitRe  = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	devVersionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+~dev\.[0-9]+\.g[0-9a-f]{7,40}$`)
	devSHARe     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Dev errors. The wire carries text only, so the client recognizes these by
// their message (see classifyDevError).
var (
	ErrDevNotFound  = errors.New("dev build isn't published (it may have been removed)")
	ErrDevAmbiguous = errors.New("matches more than one dev build; type more characters")
	ErrDevNotNewer  = errors.New("dev build is not newer than the installed version")
)

// devError is a plain message that matches one of the sentinels with errors.Is.
type devError struct {
	msg  string
	kind error
}

func (e *devError) Error() string        { return e.msg }
func (e *devError) Is(target error) bool { return target == e.kind }

const (
	devNotFoundSuffix  = "isn't published (it may have been removed)"
	devAmbiguousSuffix = "matches more than one dev build; type more characters"
	devNotNewerPart    = "is not newer than the installed version"
)

// classifyDevError turns the message the helper sent back into a typed error.
func classifyDevError(err error) error {
	m := err.Error()
	switch {
	case strings.HasSuffix(m, devNotFoundSuffix):
		return &devError{m, ErrDevNotFound}
	case strings.HasSuffix(m, devAmbiguousSuffix):
		return &devError{m, ErrDevAmbiguous}
	case strings.Contains(m, devNotNewerPart):
		return &devError{m, ErrDevNotNewer}
	}
	return err
}

type devDeb struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type devBuild struct {
	Commit  string            `json:"commit"`
	Version string            `json:"version"`
	Debs    map[string]devDeb `json:"debs"`
}

type devIndex struct {
	Builds []devBuild `json:"builds"`
}

func (o *Ops) devKeyring() string  { return orDefault(o.DevKeyring, DefaultDevKeyring) }
func (o *Ops) devCacheDir() string { return orDefault(o.DevCacheDir, DefaultDevCacheDir) }

func (o *Ops) devGet(ctx context.Context, url string, max int64) ([]byte, error) {
	if o.DevGet != nil {
		return o.DevGet(ctx, url, max)
	}
	return devHTTPGet(ctx, url, max)
}

// devHTTPGet is the default fetcher: HTTPS only (also after redirects, GitHub
// serves release assets from another host), size capped.
func devHTTPGet(ctx context.Context, url string, max int64) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("only https downloads are allowed")
	}
	c := &http.Client{
		Timeout: 8 * time.Minute,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > 5 {
				return errors.New("redirect refused")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", useragent.String())
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("download too large")
	}
	return data, nil
}

// devInstallArgv is the systemd-run command line of update-dev. The deb path
// is a positional parameter of the script, never part of it.
func devInstallArgv(debPath string) []string {
	return []string{"systemd-run", "--no-block", "--unit=" + upgradeUnit, "--collect", "--property=Type=oneshot",
		"--setenv=DEBIAN_FRONTEND=noninteractive", "--setenv=APT_LISTCHANGES_FRONTEND=none",
		"/bin/sh", "-c", devInstallScript, "sh", debPath}
}

const devInstallScript = `apt-get install -y -q -o DPkg::Lock::Timeout=600 --no-install-recommends -o Dpkg::Options::=--force-confold -o Dpkg::Use-Pty=0 "$1"`

// UpdateDev installs the dev build of the commit (a unique prefix).
func (o *Ops) UpdateDev(ctx context.Context, commit string) (Status, error) {
	if !devCommitRe.MatchString(commit) {
		return Status{}, errors.New("the commit must be 7 to 40 lowercase hex characters")
	}
	if !o.devMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer o.devMu.Unlock()
	if o.aptJobRunning(ctx) {
		return Status{}, ErrBusy
	}

	c, err := config.Load(o.nodespotConf())
	if err != nil {
		return Status{}, fmt.Errorf("cannot read the configuration: %w", err)
	}
	if c.UpdatesURL == "" {
		return Status{}, errors.New("dev builds are not available: no [updates] url configured")
	}
	dir := o.devCacheDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Status{}, fmt.Errorf("cannot create the cache directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return Status{}, fmt.Errorf("cannot secure the cache directory: %w", err)
	}
	devClean(dir)

	bust := "?t=" + strconv.FormatInt(time.Now().Unix(), 10)
	ictx, cancel := context.WithTimeout(ctx, devIndexTime)
	index, err := o.devGet(ictx, c.UpdatesURL+"/dev/index.json"+bust, devIndexMax)
	if err != nil {
		cancel()
		return Status{}, fmt.Errorf("could not fetch the dev build index: %w", err)
	}
	sig, err := o.devGet(ictx, c.UpdatesURL+"/dev/index.json.sig"+bust, devSigMax)
	cancel()
	if err != nil {
		return Status{}, fmt.Errorf("could not fetch the dev build index signature: %w", err)
	}
	if err := o.devVerify(ctx, dir, index, sig); err != nil {
		return Status{}, err
	}

	var idx devIndex
	if err := json.Unmarshal(index, &idx); err != nil {
		return Status{}, errors.New("the dev build index is not valid")
	}
	var found *devBuild
	for i := range idx.Builds {
		if strings.HasPrefix(strings.ToLower(idx.Builds[i].Commit), commit) {
			if found != nil {
				return Status{}, &devError{fmt.Sprintf("%s %s", commit, devAmbiguousSuffix), ErrDevAmbiguous}
			}
			found = &idx.Builds[i]
		}
	}
	if found == nil {
		return Status{}, &devError{fmt.Sprintf("dev build %s %s", commit, devNotFoundSuffix), ErrDevNotFound}
	}

	out, code, err := o.Run.Run(ctx, "dpkg", "--print-architecture")
	arch := strings.TrimSpace(out)
	if err != nil || code != 0 || arch == "" {
		return Status{}, errors.New("cannot determine the architecture")
	}
	deb, ok := found.Debs[arch]
	if !ok {
		return Status{}, fmt.Errorf("no dev build for this architecture (%s)", arch)
	}
	if !devVersionRe.MatchString(found.Version) {
		return Status{}, errors.New("the dev build has an invalid version")
	}
	if !strings.HasPrefix(deb.URL, "https://") || deb.Size <= 0 || deb.Size > devDebMax || !devSHARe.MatchString(deb.SHA256) {
		return Status{}, errors.New("the dev build index entry is not valid")
	}

	st, err := o.installed(ctx)
	if err != nil {
		return st, err
	}
	if st.Installed == "" {
		return Status{}, errors.New("nodespot is not installed from a package")
	}
	_, code, err = o.Run.Run(ctx, "dpkg", "--compare-versions", found.Version, "gt", st.Installed)
	if err != nil || code > 1 {
		return Status{}, errors.New("cannot compare the versions")
	}
	if code != 0 {
		return Status{}, &devError{fmt.Sprintf("dev build %s %s %s", found.Version, devNotNewerPart, st.Installed), ErrDevNotNewer}
	}

	data, err := o.devGet(ctx, deb.URL, deb.Size)
	if err != nil {
		return Status{}, fmt.Errorf("could not download the dev build: %w", err)
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != deb.Size || hex.EncodeToString(sum[:]) != deb.SHA256 {
		return Status{}, errors.New("the downloaded dev build does not match the index (size or checksum)")
	}
	path := filepath.Join(dir, "nodespot-dev.deb")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return Status{}, fmt.Errorf("cannot store the dev build: %w", err)
	}
	fail := func(err error) (Status, error) {
		os.Remove(path)
		return Status{}, err
	}
	fields, code, err := o.Run.Run(ctx, "dpkg-deb", "-f", path, "Package", "Version")
	if err != nil || code != 0 {
		return fail(errors.New("the downloaded file is not a valid package"))
	}
	pkg, ver := debFields(fields)
	if pkg != pkgName || ver != found.Version {
		return fail(errors.New("the downloaded package does not match the index"))
	}

	o.applyMu.Lock()
	defer o.applyMu.Unlock()
	if o.aptJobRunning(ctx) {
		return fail(ErrBusy)
	}
	out, code, err = o.Run.Run(ctx, devInstallArgv(path)...)
	o.resetJob()
	if err != nil {
		return fail(fmt.Errorf("systemd-run: %w", err))
	}
	if code != 0 {
		return fail(fmt.Errorf("systemd-run failed: %s", LastLines(out, 5)))
	}
	st, err = o.installed(ctx)
	if err != nil {
		return st, err
	}
	st.Job = JobRunning
	return st, nil
}

// devVerify checks the detached signature of the index with gpgv.
func (o *Ops) devVerify(ctx context.Context, dir string, index, sig []byte) error {
	ip := filepath.Join(dir, "index.json")
	sp := filepath.Join(dir, "index.json.sig")
	defer os.Remove(ip)
	defer os.Remove(sp)
	if err := os.WriteFile(ip, index, 0o600); err != nil {
		return fmt.Errorf("cannot store the dev build index: %w", err)
	}
	if err := os.WriteFile(sp, sig, 0o600); err != nil {
		return fmt.Errorf("cannot store the dev build index: %w", err)
	}
	_, code, err := o.Run.Run(ctx, "gpgv", "--keyring", o.devKeyring(), sp, ip)
	if err != nil {
		return fmt.Errorf("cannot check the dev build index signature: %w", err)
	}
	if code != 0 {
		return errors.New("the dev build index signature is not valid")
	}
	return nil
}

// devClean removes what an earlier run left in the cache directory.
func devClean(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, ".deb") || n == "index.json" || n == "index.json.sig" {
			os.Remove(filepath.Join(dir, n))
		}
	}
}

// debFields reads Package and Version from `dpkg-deb -f` output.
func debFields(s string) (pkg, ver string) {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Package":
			pkg = strings.TrimSpace(v)
		case "Version":
			ver = strings.TrimSpace(v)
		}
	}
	return
}
