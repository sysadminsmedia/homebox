package mid

import (
	"mime"
	"net/http"
	"sort"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// SecurityHeaders is a middleware that will set security headers on the response
// It includes recommended headers from OWASP that are safe for self-hosted applications.
// Reference: https://owasp.org/www-project-secure-headers/
func SecurityHeaders() func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-site")
			// clipboard-read is granted to self so the "paste image" button can pull an
			// image out of the clipboard. The browser still requires a user gesture and
			// its own permission prompt, and cross-origin frames remain blocked.
			// fullscreen is granted to self for the video player's fullscreen button.
			// usb is granted to self for printing to a label maker over WebUSB,
			// which likewise needs a gesture and the browser's device chooser.
			// publickey-credentials-{get,create} are granted to self for passkey login and registration.
			w.Header().Set("Permissions-Policy", "accelerometer=(), autoplay=(), camera=(self), cross-origin-isolated=(), display-capture=(), encrypted-media=(), fullscreen=(self), geolocation=(), gyroscope=(), keyboard-map=(), magnetometer=(), microphone=(), midi=(), payment=(), picture-in-picture=(), publickey-credentials-get=(self), publickey-credentials-create=(self), screen-wake-lock=(), sync-xhr=(self), usb=(self), web-share=(), xr-spatial-tracking=(), clipboard-read=(self), clipboard-write=(self), gamepad=(), hid=(), idle-detection=(), interest-cohort=(), serial=(), unload=()")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
			h.ServeHTTP(w, r)
		})
	}
}

// CheckSameOrigin validates browser CSRF signals on a state-changing request.
// It rejects cross-site Sec-Fetch-Site headers, rejects any Origin that does
// not canonically match originFn(r), and optionally enforces application/json.
// Non-browser clients that omit both Origin and Sec-Fetch-Site are allowed when
// requireJSON is satisfied (or false).
func CheckSameOrigin(w http.ResponseWriter, r *http.Request, originFn func(*http.Request) string, requireJSON bool) bool {
	if requireJSON {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || !strings.EqualFold(mediaType, "application/json") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_, _ = w.Write([]byte(`{"error":"unsupported_media_type","error_description":"Content-Type must be application/json"}`))
			return false
		}
	}

	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","error_description":"cross-site request rejected"}`))
		return false
	}

	if rawOrigin := strings.TrimSpace(r.Header.Get("Origin")); rawOrigin != "" {
		reqOrigin, ok := httputil.NormalizeOrigin(rawOrigin)
		expected, expOK := httputil.NormalizeOrigin(originFn(r))
		if !ok || !expOK || reqOrigin != expected {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"forbidden","error_description":"origin mismatch"}`))
			return false
		}
	}

	return true
}

// MaxBodySize is a middleware that limits the size of the request body.
// If the request body exceeds the specified maxBytes, the middleware will
// return a 413 Request Entity Too Large response.
func MaxBodySize(maxBytes int64) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes*1024*1024) // maxBytes in MB
			h.ServeHTTP(w, r)
		})
	}
}

// MaxBodySizeByPath is like MaxBodySize but picks the cap by URL path
// prefix. Useful when one route legitimately accepts a much larger body
// than the rest of the API (e.g., collection imports vs. attachment
// uploads). The longest matching prefix wins, and the match is segment-
// aware so "/api/v1/group/import" does not accidentally apply to a
// sibling like "/api/v1/group/imports". If none match, defaultMB
// applies. Sizes are in MB.
func MaxBodySizeByPath(defaultMB int64, overrides map[string]int64) func(http.Handler) http.Handler {
	prefixes := make([]string, 0, len(overrides))
	for p := range overrides {
		prefixes = append(prefixes, p)
	}
	sort.Slice(prefixes, func(i, j int) bool {
		return len(prefixes[i]) > len(prefixes[j])
	})
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := defaultMB
			for _, prefix := range prefixes {
				if r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/") {
					limit = overrides[prefix]
					break
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit*1024*1024)
			h.ServeHTTP(w, r)
		})
	}
}
