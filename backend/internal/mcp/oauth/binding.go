package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
)

const (
	// bindingCookieName holds a random per-browser value. Its hash is stored
	// on each PendingRequest, so a sign-in link only works in the browser that
	// started the authorization.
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
// cookie so several authorization tabs can be open at once, and refreshing its
// lifetime.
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

func bindingMatches(r *http.Request, pending PendingRequest) bool {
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

// ClearIntentCookie removes IntentCookieName immediately.
func ClearIntentCookie(w http.ResponseWriter, appBase string, secure bool) {
	setIntentCookie(w, appBase, "", -1, secure)
}

// PrepareStateIntent checks whether the incoming OIDC login request matches a
// pending MCP OAuth handle stored in IntentCookieName. When it matches, it
// returns (handle, true) so the caller can bind it to the freshly generated
// OIDC state via BindIntentToState; otherwise it clears any stale intent cookie.
func PrepareStateIntent(w http.ResponseWriter, r *http.Request, appBase string, secure bool) (string, bool) {
	c, err := r.Cookie(IntentCookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	// Already-bound values ("<stateHash>.<handle>") are stale for a new login.
	if strings.Contains(c.Value, ".") {
		ClearIntentCookie(w, appBase, secure)
		return "", false
	}
	if SafeEqual(r.URL.Query().Get(intentQueryParam), hashValue(c.Value)) {
		return c.Value, true
	}
	ClearIntentCookie(w, appBase, secure)
	return "", false
}

// BindIntentToState pairs an MCP OAuth handle with the newly generated OIDC
// state parameter before redirecting to the identity provider.
func BindIntentToState(w http.ResponseWriter, appBase, state, handle string, secure bool) {
	setIntentCookie(w, appBase, hashValue(state)+"."+handle, int(signInTTLSeconds), secure)
}

// MatchStateIntent returns the MCP OAuth handle bound to validatedState, if any.
func MatchStateIntent(r *http.Request, validatedState string) (string, bool) {
	if validatedState == "" {
		return "", false
	}
	c, err := r.Cookie(IntentCookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	stateHash, handle, ok := strings.Cut(c.Value, ".")
	if !ok || stateHash == "" || handle == "" {
		return "", false
	}
	if !SafeEqual(stateHash, hashValue(validatedState)) {
		return "", false
	}
	return handle, true
}

// ClearStaleIntentCookie must run when an OIDC link or ordinary login starts.
func ClearStaleIntentCookie(w http.ResponseWriter, r *http.Request, appBase string, secure bool) {
	_, _ = PrepareStateIntent(w, r, appBase, secure)
}
