// Package testidp is a minimal OIDC issuer for tests: it serves a discovery
// document and a JWKS, and signs tokens with its key.
package testidp

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

type IdP struct {
	srv    *httptest.Server
	signer jose.Signer
	// DiscoveryHits counts requests for the discovery document.
	DiscoveryHits atomic.Int64
}

// New starts an issuer that is shut down when the test ends.
func New(t testing.TB) *IdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
	idp := &IdP{}
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwks)
	})
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		idp.DiscoveryHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                idp.Issuer(),
			"jwks_uri":                              idp.srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)

	idp.signer, err = jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return idp
}

func (p *IdP) Issuer() string { return p.srv.URL }

// Close stops the issuer early, e.g. to test an unreachable issuer.
func (p *IdP) Close() { p.srv.Close() }

// Token signs a token. It starts from iss = this issuer, sub = "workload",
// aud = "homebox", and a 10 minute expiry; claims override those, and a nil
// value removes the claim.
func (p *IdP) Token(t testing.TB, claims map[string]any) string {
	t.Helper()
	base := map[string]any{
		"iss": p.Issuer(),
		"sub": "workload",
		"aud": "homebox",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
		"iat": time.Now().Unix(),
	}
	for k, v := range claims {
		if v == nil {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	payload, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := p.signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := obj.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
