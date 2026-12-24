package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
)

const (
	// bindingCookieName holds a random per-browser value. Its hash is signed
	// into each PendingRequest, so a sign-in link only works in the browser
	// that started the authorization.
	bindingCookieName = "homebox_mcp_oauth_bind"

	// intentQueryParam marks an OIDC login started by the MCP flow.
	intentQueryParam = "mcp_intent"
)

func cookiePath(appBase string) string {
	return strings.TrimRight(appBase, "/") + "/"
}

func hashValue(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func bindingCookie(r *http.Request) (string, bool) {
	c, err := r.Cookie(bindingCookieName)
	if err != nil {
		return "", false
	}
	if raw, err := base64.RawURLEncoding.DecodeString(c.Value); err != nil || len(raw) != 32 {
		return "", false
	}
	return c.Value, true
}

// ensureBinding returns the binding hash for this browser, reusing an existing
// cookie so several authorization tabs can be open at once.
func ensureBinding(w http.ResponseWriter, r *http.Request, appBase string, secure bool) string {
	value, ok := bindingCookie(r)
	if !ok {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		value = base64.RawURLEncoding.EncodeToString(buf)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     bindingCookieName,
		Value:    value,
		Path:     cookiePath(appBase),
		MaxAge:   int(signInTTLSeconds),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
	return hashValue(value)
}

func bindingMatches(r *http.Request, pending *PendingRequest) bool {
	value, ok := bindingCookie(r)
	return ok && pending.Binding != "" && SafeEqual(hashValue(value), pending.Binding)
}

func setIntentCookie(w http.ResponseWriter, appBase, value string, maxAge int, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     IntentCookieName,
		Value:    value,
		Path:     cookiePath(appBase),
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// ClearStaleIntentCookie must run when an OIDC login starts. An intent cookie
// left over from an abandoned MCP sign-in would otherwise send this unrelated
// login to the MCP consent page; only the login the MCP flow itself started
// carries the matching marker.
func ClearStaleIntentCookie(w http.ResponseWriter, r *http.Request, appBase string, secure bool) {
	c, err := r.Cookie(IntentCookieName)
	if err != nil || SafeEqual(r.URL.Query().Get(intentQueryParam), hashValue(c.Value)) {
		return
	}
	setIntentCookie(w, appBase, "", -1, secure)
}
