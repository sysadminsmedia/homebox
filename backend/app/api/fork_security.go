package main

// Fork: login hardening for an installation behind a reverse proxy.
//
//   - HBOX_OPTIONS_CLIENT_IP_HEADER: the client IP is read from this one
//     header, which must be one the proxy overwrites on every request (Caddy:
//     X-Forwarded-For, Cloudflare tunnel: CF-Connecting-IP). Behind a proxy
//     every request otherwise comes from the proxy's address, so one
//     attacker's failed logins would lock out everybody. A header the proxy
//     passes through from the client (X-Forwarded-For behind Cloudflare)
//     must not be used: the client could pick its own address.
//   - HBOX_OPTIONS_TRUSTED_PROXIES: the addresses (IPs or CIDRs, comma
//     separated) the header is accepted from. Any other device that reaches
//     the port directly could otherwise name a new address for every
//     password guess. Unset, every peer on the local network is trusted, as
//     before, and the log says so at startup.
//   - Requests that arrived over HTTPS get Strict-Transport-Security, and the
//     session cookies set on them get the Secure flag, so a later plain-HTTP
//     request to the same host never carries them.

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog/log"
)

// Set once at startup (newApp).
var (
	clientIPHeader string
	// trustedProxies: nil = every peer on the local network (loopback, RFC 1918, fc00::/7).
	trustedProxies []*net.IPNet
	// untrustedWarned: a header from a peer outside trustedProxies is logged once.
	untrustedWarned atomic.Bool
)

func setClientIPHeader(h string) {
	clientIPHeader = http.CanonicalHeaderKey(strings.TrimSpace(h))
}

// setTrustedProxies parses a comma separated list of IPs and CIDRs.
func setTrustedProxies(list string) error {
	var nets []*net.IPNet
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			ip := net.ParseIP(entry)
			if ip == nil {
				return fmt.Errorf("trusted proxy %q is not an IP address or CIDR", entry)
			}
			bits := 128
			if ip.To4() != nil {
				ip, bits = ip.To4(), 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(entry)
		if err != nil {
			return fmt.Errorf("trusted proxy %q is not an IP address or CIDR", entry)
		}
		nets = append(nets, n)
	}
	trustedProxies = nets
	untrustedWarned.Store(false)
	return nil
}

// configureClientIP applies both options and says in the log what they mean.
func configureClientIP(header, proxies string) {
	setClientIPHeader(header)
	if err := setTrustedProxies(proxies); err != nil {
		// Fail closed: with a broken list the header is trusted from nobody.
		log.Error().Err(err).Msg("HBOX_OPTIONS_TRUSTED_PROXIES: the client IP header is ignored")
		trustedProxies = []*net.IPNet{}
	}
	if clientIPHeader != "" && trustedProxies == nil {
		log.Warn().Str("header", clientIPHeader).
			Msg("HBOX_OPTIONS_TRUSTED_PROXIES is not set: the client IP header is accepted from every device " +
				"on the local network. Set it to your reverse proxy's address.")
	}
}

// clientIPFromHeader returns the configured header's IP, or "" when the
// option is off or the header is missing/invalid. The header is only taken
// from a trusted proxy (see setTrustedProxies); a client reaching the port
// directly cannot pick its own address.
func clientIPFromHeader(r *http.Request) string {
	if clientIPHeader == "" {
		return ""
	}
	// All lines of the header: a proxy may add its own line instead of
	// extending the one the client sent.
	values := r.Header.Values(clientIPHeader)
	if len(values) == 0 {
		return ""
	}
	if !fromTrustedProxy(r) {
		if !untrustedWarned.Swap(true) {
			log.Warn().Str("header", clientIPHeader).Str("peer", r.RemoteAddr).
				Msg("client IP header ignored: the request did not come from a trusted proxy " +
					"(HBOX_OPTIONS_TRUSTED_PROXIES)")
		}
		return ""
	}
	// The last entry is the one the proxy next to us added; earlier ones (a
	// proxy that appends to X-Forwarded-For) may come from the client.
	ip := strings.TrimSpace(lastValue(values[len(values)-1]))
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

func fromTrustedProxy(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if trustedProxies == nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	for _, n := range trustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// loginsInFlight caps parallel attempts per client on the rate-limited auth
// routes. The brake decides before and counts after the password check, so
// without this cap many attempts sent at once would all get through.
var loginsInFlight = struct {
	sync.Mutex
	n map[string]int
}{n: map[string]int{}}

const maxLoginsInFlight = 2

func enterLogin(key string) bool {
	loginsInFlight.Lock()
	defer loginsInFlight.Unlock()
	if loginsInFlight.n[key] >= maxLoginsInFlight {
		return false
	}
	loginsInFlight.n[key]++
	return true
}

func leaveLogin(key string) {
	loginsInFlight.Lock()
	defer loginsInFlight.Unlock()
	if loginsInFlight.n[key] <= 1 {
		delete(loginsInFlight.n, key)
		return
	}
	loginsInFlight.n[key]--
}

func lastValue(v string) string {
	if i := strings.LastIndex(v, ","); i >= 0 {
		return v[i+1:]
	}
	return v
}

func firstValue(v string) string {
	first, _, _ := strings.Cut(v, ",")
	return first
}

// requestIsHTTPS reports whether the client used HTTPS. The proxy headers
// may come from the client itself; that only makes its own cookies stricter.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(firstValue(r.Header.Get("X-Forwarded-Proto"))), "https") {
		return true
	}
	return strings.Contains(strings.ReplaceAll(r.Header.Get("Cf-Visitor"), " ", ""), `"scheme":"https"`)
}

func mwHTTPSHardening(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !requestIsHTTPS(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		// Session cookies are only set below /api/v1/users (login, refresh,
		// logout, OIDC). Other routes keep the original writer (websockets).
		if strings.HasPrefix(r.URL.Path, "/api/v1/users/") {
			w = &secureCookieWriter{ResponseWriter: w}
		}
		next.ServeHTTP(w, r)
	})
}

type secureCookieWriter struct {
	http.ResponseWriter
	done bool
}

func (w *secureCookieWriter) secure() {
	if w.done {
		return
	}
	w.done = true
	cookies := w.Header().Values("Set-Cookie")
	if len(cookies) == 0 {
		return
	}
	w.Header().Del("Set-Cookie")
	for _, c := range cookies {
		if !strings.Contains(strings.ToLower(c), "; secure") {
			c += "; Secure"
		}
		w.Header().Add("Set-Cookie", c)
	}
}

func (w *secureCookieWriter) WriteHeader(code int) {
	w.secure()
	w.ResponseWriter.WriteHeader(code)
}

func (w *secureCookieWriter) Write(b []byte) (int, error) {
	w.secure()
	return w.ResponseWriter.Write(b)
}

func (w *secureCookieWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
