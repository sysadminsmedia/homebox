// Package oidcfake provides a minimal in-process OIDC provider for tests.
package oidcfake

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// IdP serves discovery, JWKS, and a token endpoint for the "homebox" client.
// The token endpoint issues an ID token for the configured Subject, Email, and
// EmailVerified, carrying whatever Nonce the test copied from the auth URL.
type IdP struct {
	URL string

	mu            sync.Mutex
	Nonce         string
	Subject       string
	Email         string
	EmailVerified bool
}

// Set updates the claims the next token response will carry.
func (i *IdP) Set(fn func(*IdP)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	fn(i)
}

// New starts a fake provider that is shut down when the test ends.
func New(t *testing.T) *IdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	idp := &IdP{Subject: "idp-sub", Email: "user@example.com", EmailVerified: true}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	idp.URL = srv.URL

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                idp.URL,
			"authorization_endpoint":                idp.URL + "/authz",
			"token_endpoint":                        idp.URL + "/token",
			"jwks_uri":                              idp.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		idp.mu.Lock()
		claims := map[string]any{"nonce": idp.Nonce, "email": idp.Email, "email_verified": idp.EmailVerified}
		sub := idp.Subject
		idp.mu.Unlock()

		tok, err := jwt.Signed(signer).Claims(jwt.Claims{
			Issuer:   idp.URL,
			Subject:  sub,
			Audience: jwt.Audience{"homebox"},
			Expiry:   jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt: jwt.NewNumericDate(time.Now()),
		}).Claims(claims).Serialize()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": tok})
	})
	return idp
}
