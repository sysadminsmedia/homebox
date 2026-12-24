// Package httputil provides shared HTTP client hardening helpers.
package httputil

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

// RejectNonLocalNetwork returns a net.Dialer Control hook that fails any dial
// whose resolved peer IP does not satisfy isLocal. Checking the resolved
// address blocks hostnames that resolve (or re-resolve) to public addresses
// before credentials are transmitted over plaintext HTTP.
func RejectNonLocalNetwork(isLocal func(net.IP) bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); ip == nil || !isLocal(ip) {
			return fmt.Errorf("refusing insecure http connection to non-local address %s: use https", host)
		}
		return nil
	}
}

// NewHardenedClient returns an *http.Client that disables redirects (so
// Authorization headers and request bodies are never forwarded across redirect
// hops or https->http downgrades) and, for plaintext http URLs, restricts dials
// to addresses matching isLocal while bypassing proxies.
func NewHardenedClient(rawURL string, timeout time.Duration, isLocal func(net.IP) bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if u, err := url.Parse(rawURL); err == nil && u.Scheme == "http" && isLocal != nil {
		dialer := &net.Dialer{
			Timeout:   timeout,
			KeepAlive: 30 * time.Second,
			Control:   RejectNonLocalNetwork(isLocal),
		}
		transport.DialContext = dialer.DialContext
		transport.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
