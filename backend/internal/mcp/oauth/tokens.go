package oauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// TokenType identifies the purpose of a stateless OAuth token.
type TokenType string

const (
	TokenClient  TokenType = "client"
	TokenRequest TokenType = "request"
	TokenAccess  TokenType = "access"
	TokenRefresh TokenType = "refresh"
)

// SafeEqual performs a constant-time string comparison that tolerates differing lengths.
func SafeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

const keyDomainLabel = "homebox-mcp oauth key v1"

// DeriveKey derives a 32-byte key from a server secret (HBOX_AUTH_API_KEY_PEPPER)
// using domain-separated HMAC-SHA256.
func DeriveKey(secret string) []byte {
	h := hmac.New(sha256.New, []byte(keyDomainLabel))
	h.Write([]byte(secret))
	return h.Sum(nil)
}

// MAC computes an HMAC-SHA256 base64url digest of value with key.
func MAC(value string, key []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// Sign encodes non-secret data (client registrations, pending requests) with its
// token type and optional TTL into "<payload>.<mac>".
func Sign(tokenType TokenType, data map[string]any, key []byte, ttlSeconds *int64) string {
	m := make(map[string]any, len(data)+2)
	for k, v := range data {
		m[k] = v
	}
	m["t"] = string(tokenType)
	if ttlSeconds != nil {
		m["exp"] = time.Now().Unix() + *ttlSeconds
	}
	raw, err := json.Marshal(m)
	if err != nil {
		panic("token json marshal failed: " + err.Error())
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + MAC(payload, key)
}

// Verify validates a signed token's MAC, type, and expiration.
func Verify(tokenType TokenType, token string, key []byte) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, false
	}
	if !SafeEqual(parts[1], MAC(parts[0], key)) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, false
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, false
	}
	return validateClaims(tokenType, data)
}

// Seal encrypts and authenticates sensitive token payloads (such as wrapped
// Homebox session tokens) using AES-256-GCM.
func Seal(tokenType TokenType, data map[string]any, key []byte, ttlSeconds *int64) string {
	m := make(map[string]any, len(data)+2)
	for k, v := range data {
		m[k] = v
	}
	m["t"] = string(tokenType)
	if ttlSeconds != nil {
		m["exp"] = time.Now().Unix() + *ttlSeconds
	}
	plaintext, err := json.Marshal(m)
	if err != nil {
		panic("token json marshal failed: " + err.Error())
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		panic("aes cipher init failed: " + err.Error())
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		panic("gcm init failed: " + err.Error())
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, []byte(tokenType))
	return base64.RawURLEncoding.EncodeToString(sealed)
}

// Open decrypts, authenticates, and validates an AES-256-GCM sealed token.
func Open(tokenType TokenType, token string, key []byte) (map[string]any, bool) {
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, false
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns {
		return nil, false
	}
	plaintext, err := gcm.Open(nil, sealed[:ns], sealed[ns:], []byte(tokenType))
	if err != nil {
		return nil, false
	}
	var data map[string]any
	if err := json.Unmarshal(plaintext, &data); err != nil {
		return nil, false
	}
	return validateClaims(tokenType, data)
}

func validateClaims(tokenType TokenType, data map[string]any) (map[string]any, bool) {
	t, _ := data["t"].(string)
	if TokenType(t) != tokenType {
		return nil, false
	}
	if expVal, ok := data["exp"]; ok && expVal != nil {
		expFloat, ok := expVal.(float64)
		if !ok || int64(expFloat) <= time.Now().Unix() {
			return nil, false
		}
	}
	return data, true
}
