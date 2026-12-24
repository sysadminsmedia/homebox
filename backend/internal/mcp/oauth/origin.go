package oauth

import (
	"net/http"
	"strings"
)

// RequestOrigin resolves the external origin (scheme://host) of r. The OAuth
// router and the MCP endpoint must both use it: tokens are bound to the origin
// seen at authorization time and compared with the one seen on each call.
func RequestOrigin(r *http.Request, baseURL func(*http.Request) string, isSecure func(*http.Request) bool) string {
	if baseURL != nil {
		if o := strings.TrimRight(baseURL(r), "/"); o != "" {
			return o
		}
	}
	scheme := "http"
	if r.TLS != nil || (isSecure != nil && isSecure(r)) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
