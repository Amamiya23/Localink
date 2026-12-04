package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"localink/internal/platform"
)

var (
	ErrAllTimeout  = errors.New("ERR_ALL_TIMEOUT")
	ErrConnRefused = errors.New("ERR_CONN_REFUSED")
)

type DialOptions struct {
	Port           int
	LastKnownIP    netip.Addr
	Candidates     []netip.Addr
	Alternate      []netip.AddrPort // Discovered endpoints on other listener ports.
	LocalIPs       []netip.Addr     // Nil discovers local physical IPv4 addresses.
	FallbackDelay  time.Duration
	AttemptTimeout time.Duration
}

type dialResult struct {
	conn *tls.Conn
	err  error
}

func DialHappyEyeballs(ctx context.Context, cfg *tls.Config, opts DialOptions) (*tls.Conn, error) {
	if cfg == nil || opts.Port < 1 || opts.Port > 65535 {
		return nil, errors.New("dial requires a TLS configuration and a valid port")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.FallbackDelay <= 0 {
		opts.FallbackDelay = 300 * time.Millisecond
	}
	if opts.AttemptTimeout <= 0 {
		opts.AttemptTimeout = 5 * time.Second
	}
	primary, fallback := dialOrder(opts)
	if len(primary) == 0 && len(opts.Alternate) == 0 {
		return nil, errors.New("no peer IP addresses to dial")
	}
	dialCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan dialResult)
	endpoints := func(ips []netip.Addr) []netip.AddrPort {
		addresses := make([]netip.AddrPort, 0, len(ips))
		for _, ip := range ips {
			addresses = append(addresses, netip.AddrPortFrom(ip, uint16(opts.Port)))
		}
		return addresses
	}
	primaryEndpoints := endpoints(primary)
	fallbackEndpoints := endpoints(fallback)
	for _, addr := range opts.Alternate {
		if addr.IsValid() && addr.Port() != 0 {
			fallbackEndpoints = append(fallbackEndpoints, addr)
		}
	}
	if len(primaryEndpoints) == 0 {
		primaryEndpoints, fallbackEndpoints = fallbackEndpoints, nil
	}
	if len(primaryEndpoints) == 0 {
		return nil, errors.New("no peer IP addresses to dial")
	}
	start := func(addresses []netip.AddrPort) {
		for _, endpoint := range addresses {
			address := endpoint.String()
			go func() {
				attemptCtx, stop := context.WithTimeout(dialCtx, opts.AttemptTimeout)
				defer stop()
				conn, err := dialTLS(attemptCtx, cfg, address)
				if err != nil {
					err = fmt.Errorf("%s: %w", address, err)
				}
				select {
				case results <- dialResult{conn, err}:
				case <-dialCtx.Done():
					if conn != nil {
						_ = conn.Close()
					}
				}
			}()
		}
	}
	start(primaryEndpoints)
	remaining := len(primaryEndpoints)
	var timerC <-chan time.Time
	if len(fallbackEndpoints) > 0 {
		timer := time.NewTimer(opts.FallbackDelay)
		defer timer.Stop()
		timerC = timer.C
	}
	var failures []error
	for {
		select {
		case result := <-results:
			if result.conn != nil {
				return result.conn, nil
			}
			failures = append(failures, result.err)
			remaining--
		case <-timerC:
			remaining += len(fallbackEndpoints)
			start(fallbackEndpoints)
			fallbackEndpoints, timerC = nil, nil
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, classifyDialErrors(append(failures, ctx.Err()))
			}
			return nil, ctx.Err()
		}
		if remaining == 0 {
			if len(fallbackEndpoints) == 0 {
				return nil, classifyDialErrors(failures)
			}
			remaining = len(fallbackEndpoints)
			start(fallbackEndpoints)
			fallbackEndpoints, timerC = nil, nil
		}
	}
}

func dialOrder(opts DialOptions) (primary, fallback []netip.Addr) {
	locals := opts.LocalIPs
	if locals == nil {
		candidates, _ := platform.CandidateIPs(true)
		for _, candidate := range candidates {
			locals = append(locals, candidate.IP)
		}
	}
	seen := make(map[netip.Addr]bool)
	last := opts.LastKnownIP.Unmap()
	if last.IsValid() {
		primary = append(primary, last)
		seen[last] = true
	}
	for _, ip := range opts.Candidates {
		ip = ip.Unmap()
		if !ip.IsValid() || seen[ip] {
			continue
		}
		seen[ip] = true
		sameSubnet := false
		for _, local := range locals {
			if platform.SameSlash24(ip, local) {
				sameSubnet = true
				break
			}
		}
		if sameSubnet {
			primary = append(primary, ip)
		} else {
			fallback = append(fallback, ip)
		}
	}
	if len(primary) == 0 && len(fallback) > 0 {
		primary, fallback = fallback[:1], fallback[1:]
	}
	return primary, fallback
}

func dialTLS(ctx context.Context, cfg *tls.Config, address string) (*tls.Conn, error) {
	dialer := tls.Dialer{Config: cfg}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return conn.(*tls.Conn), nil
}

func classifyDialErrors(failures []error) error {
	kind := ErrAllTimeout
	for _, err := range failures {
		var netErr net.Error
		switch {
		case errors.Is(err, connectionRefused), errors.Is(err, connectionReset):
			kind = ErrConnRefused
		case errors.As(err, &netErr) && netErr.Timeout():
			// A refused or reset connection takes precedence over a timeout.
		default:
			// Preserve authentication failures and other network errors.
			return errors.Join(failures...)
		}
	}
	return errors.Join(append([]error{kind}, failures...)...)
}
