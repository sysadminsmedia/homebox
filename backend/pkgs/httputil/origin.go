package httputil

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// GetScheme returns "https" if the request arrived over TLS directly, or via a
// trusted proxy whose first X-Forwarded-Proto hop is "https". Otherwise "http".
func GetScheme(r *http.Request, trustProxy bool) string {
	if r != nil && r.TLS != nil {
		return schemeHTTPS
	}
	if r != nil && trustProxy {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
		if strings.EqualFold(strings.TrimSpace(first), schemeHTTPS) {
			return schemeHTTPS
		}
	}
	return schemeHTTP
}

// NormalizeOrigin canonicalizes an HTTP(S) origin string (scheme + host +
// non-default port) with lowercase scheme/host and no trailing slash. It
// rejects embedded userinfo, paths other than "/" or "", queries, and fragments.
func NormalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != schemeHTTP && scheme != schemeHTTPS {
		return "", false
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	if u.Path != "" && u.Path != "/" {
		return "", false
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return "", false
	}
	port := u.Port()
	if (scheme == schemeHTTPS && port == "443") || (scheme == schemeHTTP && port == "80") {
		port = ""
	}
	var host string
	switch {
	case port != "":
		host = net.JoinHostPort(hostname, port)
	case strings.Contains(hostname, ":"):
		host = "[" + hostname + "]"
	default:
		host = hostname
	}
	return scheme + "://" + host, true
}

// CanonicalRequestOrigin returns the trusted normalized origin for r.
// When configuredHostname is set, it takes precedence (using GetScheme if it
// omits a scheme). Otherwise it uses GetScheme(r, trustProxy) + "://" + r.Host.
// X-Forwarded-Host is never trusted.
func CanonicalRequestOrigin(r *http.Request, configuredHostname string, trustProxy bool) string {
	host := strings.TrimSpace(configuredHostname)
	if host != "" {
		host = strings.TrimRight(host, "/")
		if !strings.Contains(host, "://") {
			host = GetScheme(r, trustProxy) + "://" + host
		}
		if norm, ok := NormalizeOrigin(host); ok {
			return norm
		}
		return host
	}
	if r == nil || strings.TrimSpace(r.Host) == "" {
		return ""
	}
	candidate := GetScheme(r, trustProxy) + "://" + strings.TrimSpace(r.Host)
	if norm, ok := NormalizeOrigin(candidate); ok {
		return norm
	}
	return ""
}

// IsSecureRequest reports whether auth cookies set for r should carry the
// Secure attribute: always when explicitSecure is true, when the request
// arrived over HTTPS (directly or via a trusted proxy's first hop), or when
// configuredHostname uses https://.
func IsSecureRequest(r *http.Request, explicitSecure bool, configuredHostname string, trustProxy bool) bool {
	if explicitSecure {
		return true
	}
	if GetScheme(r, trustProxy) == schemeHTTPS {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(configuredHostname)), schemeHTTPS+"://")
}
