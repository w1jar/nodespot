package tlscert

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// Status is the HTTPS listener's state.
type Status struct {
	Enabled bool `json:"enabled"`
	Running bool `json:"running"`
	// Listen is the listen address; Port its port.
	Listen string `json:"listen"`
	Port   int    `json:"port"`
	// Error says why the listener is not running although it is enabled
	// (port in use, no certificate).
	Error string `json:"error,omitempty"`
	// Cert is the certificate in use (nil when there is none).
	Cert *Info `json:"cert,omitempty"`
}

// Listener runs an HTTPS server next to the HTTP one and starts and stops it
// on demand. A failure to start is reported in Status, never fatal: HTTP
// keeps working.
type Listener struct {
	Addr    string
	Handler http.Handler
	Source  *SelfSigned
	Logger  *log.Logger

	mu      sync.Mutex
	enabled bool
	srv     *http.Server
	err     string
	done    chan struct{}
}

// Apply starts or stops the listener and returns the new status.
func (l *Listener) Apply(enabled bool) Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.enabled = enabled
	if !enabled {
		l.stopLocked()
		l.err = ""
	} else if l.srv == nil {
		l.err = ""
		if err := l.startLocked(); err != nil {
			l.err = err.Error()
			if l.Logger != nil {
				l.Logger.Printf("https: %v (HTTP keeps working)", err)
			}
		}
	}
	return l.statusLocked()
}

func (l *Listener) startLocked() error {
	if _, err := l.certErr(); err != nil {
		return fmt.Errorf("certificate: %w", err)
	}
	ln, err := net.Listen("tcp", l.Addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           l.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          l.Logger,
		TLSConfig: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: GetCertificate(l.Source),
			NextProtos:     []string{"h2", "http/1.1"},
		},
	}
	done := make(chan struct{})
	l.srv, l.done = srv, done
	if l.Logger != nil {
		l.Logger.Printf("https listening on https://%s", ln.Addr())
	}
	go func() {
		defer close(done)
		err := srv.ServeTLS(ln, "", "")
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.mu.Lock()
			if l.srv == srv {
				l.srv, l.err = nil, err.Error()
			}
			l.mu.Unlock()
		}
	}()
	return nil
}

func (l *Listener) certErr() (*Info, error) {
	_, info, err := l.Source.Certificate()
	if err != nil {
		return nil, err
	}
	return &info, nil
}

func (l *Listener) stopLocked() {
	if l.srv == nil {
		return
	}
	srv, done := l.srv, l.done
	l.srv = nil
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if srv.Shutdown(ctx) != nil {
		_ = srv.Close()
	}
	<-done
}

// Close stops the listener (a later Apply may start it again).
func (l *Listener) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopLocked()
}

// Status reports the listener and the certificate.
func (l *Listener) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.statusLocked()
}

func (l *Listener) statusLocked() Status {
	st := Status{Enabled: l.enabled, Running: l.srv != nil, Listen: l.Addr, Error: l.err}
	if _, p, err := net.SplitHostPort(l.Addr); err == nil {
		fmt.Sscanf(p, "%d", &st.Port)
	}
	if l.enabled {
		if info, err := l.certErr(); err == nil {
			st.Cert = info
		}
	}
	return st
}
