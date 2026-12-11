package qsosync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/store"
)

// maxResponse caps what the client reads from the host.
const maxResponse = 16 << 20

// MaxRequestBody caps a POST /api/qsosync/changes body on the host.
const MaxRequestBody = 8 << 20

// MaxItems caps the QSOs and the tombstones of one POST /api/qsosync/changes.
const MaxItems = store.SyncPageMax * 2

type pairRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type pairResponse struct {
	Token string `json:"token"`
	Name  string `json:"name"`
}

// PairRequest and PairResponse are the bodies of POST /api/qsosync/pair (for the API package).
type (
	PairRequest  = pairRequest
	PairResponse = pairResponse
)

// ChangesRequest is the body of POST /api/qsosync/changes.
type ChangesRequest struct {
	QSOs    []qsolog.QSO      `json:"qsos"`
	Deleted []store.Tombstone `json:"deleted"`
}

// pinState checks the host's certificate: with want set it must have that SHA-256; without, the first one seen is
// recorded (pairing, trust on first use).
type pinState struct {
	want string
	mu   sync.Mutex
	got  string
}

func (p *pinState) seen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.got
}

// errCertChanged is a host certificate other than the pinned one.
var errCertChanged = errors.New("the other node's certificate has changed: unpair and pair again if that node was reinstalled or renamed")

func (p *pinState) verify(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("the other node sent no certificate")
	}
	sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
	fp := hex.EncodeToString(sum[:])
	if p.want != "" {
		if subtle.ConstantTimeCompare([]byte(fp), []byte(p.want)) != 1 {
			return errCertChanged
		}
		return nil
	}
	p.mu.Lock()
	p.got = fp
	p.mu.Unlock()
	return nil
}

type client struct {
	hc *http.Client
	// skew is the host's clock minus this node's, from the Date header of the last answer (dated: one was read).
	skew  time.Duration
	dated bool
}

// httpClient is a client for the host: no proxy, no redirects, and over HTTPS the certificate is checked against the pin
// instead of a certificate authority (nodes use self-signed certificates).
func (s *Service) httpClient(pin *pinState) *client {
	dial := s.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		dial = d.DialContext
	}
	tr := &http.Transport{
		Proxy:       nil,
		DialContext: dial,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// The chain is not checked against a certificate authority: VerifyConnection checks the pinned fingerprint.
			InsecureSkipVerify: true, //nolint:gosec // pinned below
			VerifyConnection:   pin.verify,
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConns:          2,
		IdleConnTimeout:       30 * time.Second,
	}
	return &client{hc: &http.Client{
		Transport: tr,
		Timeout:   2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// HTTPError is an error answer of the host.
type HTTPError struct {
	Status  int
	Code    string
	Message string
}

func (e *HTTPError) Error() string {
	switch {
	case e.Status == http.StatusUnauthorized:
		return "the other node does not know this node any more: unpair and pair again"
	case e.Code == "bad_code":
		return ErrBadCode.Error()
	case e.Status == http.StatusNotFound:
		return "the other node does not offer QSO sync (update nodespot there)"
	case e.Message != "":
		return fmt.Sprintf("the other node answered: %s", e.Message)
	}
	return fmt.Sprintf("the other node answered HTTP %d", e.Status)
}

// do sends a request to the host and decodes a JSON answer into out.
func (c *client) do(ctx context.Context, base, method, path, token string, body, out any) error {
	defer c.hc.CloseIdleConnections()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(auth.CSRFHeader, "1")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	sent := time.Now()
	resp, err := c.hc.Do(req)
	if err == nil {
		if d, derr := http.ParseTime(resp.Header.Get("Date")); derr == nil {
			got := time.Now()
			c.skew, c.dated = d.Sub(sent.Add(got.Sub(sent)/2)), true
		}
	}
	if err != nil {
		if errors.Is(err, errCertChanged) {
			return errCertChanged
		}
		return fmt.Errorf("cannot reach the other node: %s", plainNetErr(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("cannot read the other node's answer: %w", err)
	}
	if len(data) > maxResponse {
		return errors.New("the other node's answer is too large")
	}
	if resp.StatusCode != http.StatusOK {
		he := &HTTPError{Status: resp.StatusCode}
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil {
			he.Code, he.Message = e.Error, e.Message
		}
		return he
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return errors.New("the other node's answer is not valid (is that address a nodespot node?)")
		}
	}
	return nil
}

// plainNetErr shortens a transport error for the UI.
func plainNetErr(err error) string {
	var ue interface{ Unwrap() error }
	for errors.As(err, &ue) {
		inner := ue.Unwrap()
		if inner == nil {
			break
		}
		err = inner
		if _, ok := err.(*net.OpError); ok {
			break
		}
	}
	msg := err.Error()
	if strings.Contains(msg, "server gave HTTP response to HTTPS client") {
		return "that address does not speak HTTPS (try http:// or the HTTPS port)"
	}
	if strings.Contains(msg, "first record does not look like a TLS handshake") {
		return "that address does not speak HTTPS (try http:// or the HTTPS port)"
	}
	return msg
}
