package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/debver"
	"github.com/w1jar/nodespot/internal/helper"
)

// Dev builds: on-demand builds of any branch, installed by commit hash. The
// manager only looks them up for display (the index is fetched without a
// signature check); the helper downloads and verifies the signed index itself
// before it installs anything.

// Errors of the dev build lookup (the helper reports the same values).
var (
	ErrDevNotFound  = helper.ErrDevNotFound
	ErrDevAmbiguous = helper.ErrDevAmbiguous
	ErrDevNotNewer  = helper.ErrDevNotNewer
)

// DevBuild is one entry of dev/index.json, as shown to the user.
type DevBuild struct {
	Commit  string   `json:"commit"`
	Branch  string   `json:"branch"`
	Subject string   `json:"subject"`
	Notes   string   `json:"notes"`
	Date    string   `json:"date"`
	Version string   `json:"version"`
	Archs   []string `json:"archs"`
}

// DevInfo is the API object of GET /api/updates/dev.
type DevInfo struct {
	Build     DevBuild `json:"build"`
	Installed string   `json:"installed"`
	// Newer: the build's version is newer than the installed one, so the
	// helper will install it.
	Newer bool `json:"newer"`
}

// DevFetchFunc looks up the dev build whose commit starts with prefix
// (lowercase hex). It returns ErrDevNotFound, ErrDevAmbiguous, or an error
// when the index cannot be fetched.
type DevFetchFunc func(ctx context.Context, prefix string) (DevBuild, error)

var devCommitRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// NormalizeDevCommit lowercases s and reports whether it is 7 to 40 hex digits.
func NormalizeDevCommit(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	return s, devCommitRe.MatchString(s)
}

const (
	maxDevIndex   = 256 << 10
	maxDevSubject = 200
)

type devIndexFile struct {
	Builds []struct {
		DevBuild
		Debs map[string]json.RawMessage `json:"debs"`
	} `json:"builds"`
}

// HTTPDevFetch returns a DevFetchFunc reading <baseURL>/dev/index.json (with a
// cache buster). An empty URL yields nil (dev builds disabled).
func HTTPDevFetch(baseURL string, client *http.Client) DevFetchFunc {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: fetchTimeout}
	}
	return func(ctx context.Context, prefix string) (DevBuild, error) {
		ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		u := baseURL + "/dev/index.json?t=" + strconv.FormatInt(time.Now().Unix(), 10)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return DevBuild{}, err
		}
		req.Header.Set("Cache-Control", "no-cache")
		req.Header.Set("User-Agent", useragent.String())
		resp, err := client.Do(req)
		if err != nil {
			return DevBuild{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return DevBuild{}, fmt.Errorf("dev/index.json: %s", resp.Status)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxDevIndex+1))
		if err != nil {
			return DevBuild{}, fmt.Errorf("dev/index.json: %w", err)
		}
		if len(data) > maxDevIndex {
			return DevBuild{}, errors.New("dev/index.json: too large")
		}
		var idx devIndexFile
		if err := json.Unmarshal(data, &idx); err != nil {
			return DevBuild{}, fmt.Errorf("dev/index.json: %w", err)
		}
		var found *DevBuild
		n := 0
		for i := range idx.Builds {
			b := &idx.Builds[i]
			if !strings.HasPrefix(strings.ToLower(b.Commit), prefix) {
				continue
			}
			n++
			found = &b.DevBuild
			found.Archs = found.Archs[:0]
			for a := range b.Debs {
				found.Archs = append(found.Archs, a)
			}
			sort.Strings(found.Archs)
		}
		switch {
		case n == 0:
			return DevBuild{}, fmt.Errorf("dev build %s %w", prefix, errNotPublished)
		case n > 1:
			return DevBuild{}, fmt.Errorf("%s %w", prefix, errManyBuilds)
		}
		b := *found
		b.Commit = strings.ToLower(b.Commit)
		b.Version = strings.TrimSpace(b.Version)
		if r := []rune(b.Subject); len(r) > maxDevSubject {
			b.Subject = string(r[:maxDevSubject]) + "…"
		}
		if r := []rune(b.Notes); len(r) > maxNotes {
			b.Notes = string(r[:maxNotes]) + "…"
		}
		if b.Archs == nil {
			b.Archs = []string{}
		}
		return b, nil
	}
}

// The user-facing messages of the two lookup refusals; they end with the
// sentinels' own text so errors.Is matches (see devErr).
var (
	errNotPublished = &devSentinel{"isn't published (it may have been removed)", ErrDevNotFound}
	errManyBuilds   = &devSentinel{"matches more than one dev build; type more characters", ErrDevAmbiguous}
)

// devSentinel is a message that matches a sentinel with errors.Is.
type devSentinel struct {
	msg  string
	kind error
}

func (e *devSentinel) Error() string        { return e.msg }
func (e *devSentinel) Is(target error) bool { return target == e.kind }

// DevLookup finds the dev build whose commit starts with prefix (7 to 40 hex
// digits, any case) and reports whether it is newer than the installed
// version. A failed fetch is a *CheckError.
func (m *Manager) DevLookup(ctx context.Context, prefix string) (DevInfo, error) {
	prefix, ok := NormalizeDevCommit(prefix)
	if !ok {
		return DevInfo{}, errors.New("the commit must be 7 to 40 hex characters")
	}
	if m.DevFetch == nil {
		return DevInfo{}, ErrNoSource
	}
	b, err := m.DevFetch(ctx, prefix)
	if err != nil {
		if errors.Is(err, ErrDevNotFound) || errors.Is(err, ErrDevAmbiguous) {
			return DevInfo{}, err
		}
		return DevInfo{}, &CheckError{Err: err}
	}
	if !devVersionRe.MatchString(b.Version) {
		return DevInfo{}, &CheckError{Err: fmt.Errorf("dev/index.json: invalid version %q", b.Version)}
	}
	m.syncChannel(ctx)
	m.mu.Lock()
	installed := m.installedLocked()
	m.mu.Unlock()
	return DevInfo{Build: b, Installed: installed, Newer: installed != "" && debver.Compare(b.Version, installed) > 0}, nil
}

var devVersionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+~dev\.[0-9]+\.g[0-9a-f]{7,40}$`)

// InstallDev starts the install of the dev build of commit through the
// helper, which refuses while another job runs (helper.ErrBusy), and returns
// the state like Apply.
func (m *Manager) InstallDev(ctx context.Context, commit string) (Info, error) {
	if m.Helper == nil {
		return Info{}, ErrUnavailable
	}
	commit, ok := NormalizeDevCommit(commit)
	if !ok {
		return Info{}, errors.New("the commit must be 7 to 40 hex characters")
	}
	st, err := m.Helper.UpdateDev(ctx, commit)
	if err != nil {
		return Info{}, err
	}
	in := m.compose(st, nil)
	if m.OS != nil {
		os := m.OS.Info(ctx)
		in.OS = &os
	}
	return in, nil
}
