package transport

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"time"

	"localink/internal/core/identity"
)

// HTTPClient connects through the same TLS endpoint selection used by all
// Localink clients. The caller owns the transport and its idle connections.
func HTTPClient(id *identity.Identity, pin string, endpoint DialOptions) (*http.Client, string) {
	return HTTPClientWithResponseTimeout(id, pin, endpoint, 10*time.Second)
}

// HTTPClientWithResponseTimeout allows long polls to set their own header deadline.
func HTTPClientWithResponseTimeout(id *identity.Identity, pin string, endpoint DialOptions, timeout time.Duration) (*http.Client, string) {
	config := NewClientTLSConfig(id, pin, nil)
	config.NextProtos = []string{"http/1.1"}
	client := &http.Client{
		Transport: &http.Transport{
			DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return DialHappyEyeballs(ctx, config, endpoint)
			},
			ResponseHeaderTimeout: timeout,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	ip := endpoint.LastKnownIP
	if !ip.IsValid() && len(endpoint.Candidates) > 0 {
		ip = endpoint.Candidates[0]
	}
	if !ip.IsValid() && len(endpoint.Alternate) > 0 {
		ip = endpoint.Alternate[0].Addr()
	}
	if !ip.IsValid() {
		return client, "https://localink.invalid:" + strconv.Itoa(endpoint.Port)
	}
	return client, "https://" + net.JoinHostPort(ip.String(), strconv.Itoa(endpoint.Port))
}
