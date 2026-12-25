package v1

import (
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// allowSlowResponse clears the server's write deadline for the current
// response.
//
// http.Server.WriteTimeout is an absolute deadline armed when the request is
// read, not an idle timeout — it does not extend as bytes are written. Any
// response that takes longer than Web.WriteTimeout (10s by default) is
// therefore severed mid-body, at whatever offset throughput happened to reach.
// For a streamed backup or attachment that means a silently truncated file
// rather than an error the user can act on.
//
// Handlers that stream a blob of user-controlled size must call this before
// writing the body. Failure is non-fatal and only logged: if some middleware in
// the chain wraps the ResponseWriter without an Unwrap method, the deadline
// stays in place and large downloads keep failing, so the log line is the
// breadcrumb back to this comment.
func allowSlowResponse(w http.ResponseWriter, r *http.Request) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
		log.Warn().Err(err).
			Str("path", r.URL.Path).
			Msg("could not clear write deadline; large downloads may be truncated by web.write_timeout")
	}
}

// slowUploadTimeout bounds an attachment upload that outlasts the server's
// read and write timeouts.
const slowUploadTimeout = time.Hour

// allowSlowUpload extends the deadlines for a request with a large body.
//
// http.Server.ReadTimeout covers reading the whole body and WriteTimeout is
// armed when the headers are read, so with the 10s defaults a video uploaded
// over a phone connection is cut off. The body size stays capped by the
// max body size middleware. Failure is only logged, as in allowSlowResponse.
func allowSlowUpload(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(slowUploadTimeout)
	if err := errors.Join(rc.SetReadDeadline(deadline), rc.SetWriteDeadline(deadline)); err != nil {
		log.Warn().Err(err).
			Str("path", r.URL.Path).
			Msg("could not extend deadlines; slow uploads may be cut off by web.read_timeout")
	}
}

// videoContentType returns the type to serve a video attachment as, or "" when
// the attachment is not a video. Rows stored before video sniffing have
// application/octet-stream, and every Ogg file is detected as application/ogg,
// so those fall back to the file name.
func videoContentType(mimeType, title string) string {
	if strings.HasPrefix(mimeType, "video/") {
		return mimeType
	}
	if mimeType != "" && mimeType != "application/octet-stream" && mimeType != "application/ogg" {
		return ""
	}
	switch strings.ToLower(filepath.Ext(title)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".3gp":
		return "video/3gpp"
	case ".3g2":
		return "video/3gpp2"
	case ".ogv":
		return "video/ogg"
	}
	return ""
}

// GetHBURL determines the base URL of the Homebox instance using the following priority:
// 1. Configured hostname from Options.Hostname
// 2. X-Forwarded headers (if TrustProxy is enabled)
// 3. Referer header
// 4. Fallback URL (ctrl.url)
func GetHBURL(r *http.Request, options *config.Options, fallback string) string {
	// 1. Use configured hostname if set
	if options.Hostname != "" {
		return ensureScheme(options.Hostname, r, options.TrustProxy)
	}

	// 2. Use X-Forwarded headers if TrustProxy is enabled
	if options.TrustProxy {
		if xfHost := r.Header.Get("X-Forwarded-Host"); xfHost != "" {
			scheme := getScheme(r, options.TrustProxy)
			return scheme + "://" + xfHost
		}
	}

	// 3. Fall back to Referer header
	if referer := r.Header.Get("Referer"); referer != "" {
		return stripPathFromURL(referer)
	}

	// 4. Fall back to the controller's URL
	if fallback != "" {
		return stripPathFromURL(fallback)
	}

	return ""
}

// appURL returns the absolute URL of the app including the app base path, for
// links printed on labels and in exports.
func (ctrl *V1Controller) appURL(r *http.Request) string {
	return config.JoinAppBase(GetHBURL(r, &ctrl.config.Options, ctrl.url), ctrl.config.Web.AppBase)
}

// ensureScheme ensures the hostname has a proper URL scheme
func ensureScheme(hostname string, r *http.Request, trustProxy bool) string {
	// If hostname already has a scheme, use it as-is
	if strings.HasPrefix(hostname, "http://") || strings.HasPrefix(hostname, "https://") {
		return strings.TrimSuffix(hostname, "/")
	}

	// Otherwise, determine scheme from request
	scheme := getScheme(r, trustProxy)
	return scheme + "://" + hostname
}

// getScheme determines the appropriate URL scheme based on request and proxy settings
func getScheme(r *http.Request, trustProxy bool) string {
	if r.TLS != nil {
		return schemeHTTPS
	}
	if trustProxy {
		// X-Forwarded-Proto may be a comma-separated list (one entry per hop);
		// the leftmost entry is the original client-facing protocol — that's
		// what we want for user-facing URL construction. A literal equality
		// check fails on legitimate "https, http" multi-hop values.
		proto := strings.ToLower(firstHeaderValue(r.Header.Get("X-Forwarded-Proto")))
		if proto == schemeHTTPS {
			return schemeHTTPS
		}
	}
	return "http"
}

// firstHeaderValue returns the first comma-separated value from a header
// field, trimmed. RFC 7230 §3.2.2 allows multiple instances of a field to
// be combined with commas; net/http's Header.Get returns only the first
// occurrence but does NOT split combined values, so a header like
// `X-Forwarded-Proto: https, http` would otherwise fail HTTPS detection.
func firstHeaderValue(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// SecureBaseURL returns a base URL safe to embed in security-sensitive emails
// and metadata (password reset, OAuth discovery, etc.). Unlike GetHBURL it
// requires the operator-configured public hostname: request authorities such
// as Referer, Host, and X-Forwarded-Host are unauthenticated client input and
// must not choose the destination of a credential-bearing link.
//
// TrustProxy may still supply X-Forwarded-Proto when a configured hostname has
// no scheme, preserving HTTPS detection behind a reverse proxy. It never makes
// a forwarded host canonical.
//
// Returns "" when no canonical hostname is configured; security-sensitive
// callers must refuse the operation or use their own configured public URL.
func SecureBaseURL(r *http.Request, options *config.Options) string {
	if options.Hostname == "" {
		return ""
	}
	return ensureScheme(options.Hostname, r, options.TrustProxy)
}

// stripPathFromURL removes the path from a URL.
// ex. https://example.com/tools -> https://example.com
func stripPathFromURL(rawURL string) string {
	// Validate that the URL has a scheme; if not, return empty string
	if !strings.Contains(rawURL, "://") {
		log.Warn().Str("url", rawURL).Msg("URL missing scheme")
		return ""
	}

	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		log.Err(err).Msg("failed to parse URL")
		return ""
	}

	strippedURL := url.URL{Scheme: parsedURL.Scheme, Host: parsedURL.Host}

	return strippedURL.String()
}
