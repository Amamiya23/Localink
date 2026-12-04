package transport

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"localink/internal/core/identity"
)

const DefaultPort = 53318

type TrustChecker interface {
	IsTrusted(ctx context.Context, deviceID string) (bool, error)
}

type ServerOptions struct {
	Identity            *identity.Identity
	Trust               TrustChecker
	Address             string // Empty binds all IPv4 interfaces.
	PreferredPort       int    // Zero selects DefaultPort.
	StealthMode         func() bool
	PairingWindowActive func() bool
	Pair                http.Handler
	WebSocket           http.Handler
	Blob                http.Handler
}

type Server struct {
	http     *http.Server
	port     int
	done     chan struct{}
	serveErr error
}

// Listen starts a shared HTTP/1.1 TLS listener for pairing, WSS and HTTPS.
func Listen(opts ServerOptions) (*Server, error) {
	if opts.Identity == nil {
		return nil, errors.New("server identity required")
	}
	port := opts.PreferredPort
	if port == 0 {
		port = DefaultPort
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(opts.Address, strconv.Itoa(port)))
	if preferredPortUnavailable(err) {
		listener, err = net.Listen("tcp4", net.JoinHostPort(opts.Address, "0"))
	}
	if err != nil {
		return nil, fmt.Errorf("listen for Localink: %w", err)
	}
	config := NewServerTLSConfig(opts.Identity)
	server := &Server{
		http: &http.Server{
			Handler:           http.HandlerFunc(opts.serveHTTP),
			TLSConfig:         config,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       90 * time.Second,
		},
		port: listener.Addr().(*net.TCPAddr).Port,
		done: make(chan struct{}),
	}
	go func() {
		defer close(server.done)
		if err := server.http.Serve(tls.NewListener(listener, config)); !errors.Is(err, http.ErrServerClosed) {
			server.serveErr = err
		}
	}()
	return server, nil
}

func (s *Server) Port() int { return s.port }

func (s *Server) Close() error {
	err := s.http.Close()
	<-s.done
	return errors.Join(err, s.serveErr)
}

// Shutdown lets active HTTP requests finish. Upgraded WebSockets belong to
// their handler, which is responsible for closing them.
func (s *Server) Shutdown(ctx context.Context) error {
	if err := s.http.Shutdown(ctx); err != nil {
		return err
	}
	<-s.done
	return s.serveErr
}

func (opts ServerOptions) serveHTTP(w http.ResponseWriter, r *http.Request) {
	var handler http.Handler
	method := http.MethodGet
	switch {
	case strings.HasPrefix(r.URL.Path, "/v1/pair/"):
		if opts.StealthMode != nil && opts.StealthMode() && (opts.PairingWindowActive == nil || !opts.PairingWindowActive()) {
			writeError(w, http.StatusForbidden, "PAIRING_WINDOW_CLOSED", "The pairing window is closed")
			return
		}
		method, handler = http.MethodPost, opts.Pair
	case r.URL.Path == "/v1/health":
		handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		})
	case r.URL.Path == "/v1/ws":
		handler = opts.WebSocket
	case strings.HasPrefix(r.URL.Path, "/v1/blobs/"):
		handler = opts.Blob
	default:
		http.NotFound(w, r)
		return
	}
	// Require an authenticated TLS identity even for pairing. No pair handler
	// can fall through to a protected route.
	peer, err := PeerFromRequest(r)
	if err != nil {
		writeError(w, http.StatusForbidden, "UNTRUSTED_PEER", "A peer certificate is required")
		return
	}
	if method == http.MethodGet {
		var trusted bool
		if opts.Trust != nil {
			trusted, err = opts.Trust.IsTrusted(r.Context(), peer.DeviceID)
		}
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "TRUST_CHECK_FAILED", "Unable to check peer trust")
			return
		}
		if !trusted {
			writeError(w, http.StatusForbidden, "UNTRUSTED_PEER", "The peer is not trusted")
			return
		}
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if handler == nil {
		http.NotFound(w, r)
		return
	}
	handler.ServeHTTP(w, r)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Connection", "close")
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
