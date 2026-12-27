// Package control is how the web app and the root helper speak to the AMBE
// server on this machine: HTTP on a unix socket that only they may open.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
)

// DefaultSocket is the service's socket.
const DefaultSocket = "/run/nodespot-ambe/control.sock"

// ErrUnavailable is returned while the server does not run.
var ErrUnavailable = errors.New("the AMBE server is not running")

// Invalid is an error in the settings that were given.
type Invalid struct{ Reason string }

func (e Invalid) Error() string { return e.Reason }

const maxBody = 1 << 20

// Server serves a: GET /status, and PUT /settings, which answers the status.
func Server(a *app.App) *http.Server {
	m := http.NewServeMux()
	m.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) { reply(w, a.Status()) })
	m.HandleFunc("PUT /settings", func(w http.ResponseWriter, r *http.Request) {
		var s config.Settings
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		d.DisallowUnknownFields()
		if err := d.Decode(&s); err != nil {
			http.Error(w, "the settings cannot be read: "+err.Error(), http.StatusBadRequest)
			return
		}
		err := a.Change(s)
		var invalid app.Invalid
		switch {
		case errors.As(err, &invalid):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case err != nil:
			http.Error(w, "the settings cannot be saved: "+err.Error(), http.StatusInternalServerError)
		default:
			reply(w, a.Status())
		}
	})
	return &http.Server{Handler: m, ReadTimeout: 10 * time.Second}
}

func reply(w http.ResponseWriter, st app.Status) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// Client speaks to a Server.
type Client struct{ http *http.Client }

// NewClient is a client for the socket at path.
func NewClient(path string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", path)
	}
	return &Client{&http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: dial}}}
}

// Status is how the server is doing, with its settings.
func (c *Client) Status(ctx context.Context) (app.Status, error) {
	return c.do(ctx, http.MethodGet, "/status", nil)
}

// Change gives the server new settings. An error of type Invalid says what is
// wrong with them.
func (c *Client) Change(ctx context.Context, s config.Settings) (app.Status, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return app.Status{}, err
	}
	return c.do(ctx, http.MethodPut, "/settings", bytes.NewReader(b))
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (st app.Status, err error) {
	r, err := http.NewRequestWithContext(ctx, method, "http://nodespot-ambe"+path, body)
	if err != nil {
		return st, err
	}
	resp, err := c.http.Do(r)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return st, fmt.Errorf("%w (%v)", ErrUnavailable, op.Err)
		}
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		why := string(bytes.TrimSpace(b))
		if resp.StatusCode == http.StatusBadRequest {
			return st, Invalid{why}
		}
		return st, errors.New(why)
	}
	return st, json.NewDecoder(resp.Body).Decode(&st)
}
