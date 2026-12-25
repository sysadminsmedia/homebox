package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	codeTTL              = 5 * time.Minute
	signInTTLSeconds     = int64(10 * 60)
	accessTTLSeconds     = int64(60 * 60)
	refreshTTLSeconds    = int64(30 * 24 * 60 * 60)
	maxRedirectURIs      = 5
	maxRedirectURILength = 512
	maxClientNameLength  = 100

	// IntentCookieName stores the signed PendingRequest across Homebox's
	// existing OIDC login redirect/callback flow.
	IntentCookieName = "homebox_mcp_oauth_req"
)

var loopbackHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
}

// OAuthError represents a structured OAuth 2.0 error response.
type OAuthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
	Status      int    `json:"-"`
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Description)
	}
	return e.Code
}

// GrantSessionTTL is how long the Homebox session behind an MCP grant must live
// from consent, and again from each refresh, so it outlasts the refresh token.
const GrantSessionTTL = 30*24*time.Hour + time.Hour

// PendingRequest holds an in-flight OAuth authorization request signed into the
// login form or OIDC intent cookie.
type PendingRequest struct {
	ClientID      string   `json:"clientId"`
	RedirectURI   string   `json:"redirectUri"`
	CodeChallenge string   `json:"codeChallenge"`
	Resource      string   `json:"resource"`
	Scopes        []string `json:"scopes"`
	State         string   `json:"state,omitempty"`
	Binding       string   `json:"binding,omitempty"`
}

// ClientMetadata describes a dynamically registered OAuth client.
type ClientMetadata struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
}

// ClientInfo is a full registered OAuth client returned by POST /register.
type ClientInfo struct {
	ClientID                string   `json:"client_id"`
	ClientSecret            string   `json:"client_secret,omitempty"`
	ClientSecretExpiresAt   *int64   `json:"client_secret_expires_at,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
}

// TokenResponse is returned by POST /token.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// AuthInfo describes a verified, decrypted OAuth access token.
type AuthInfo struct {
	HomeboxToken string
	ClientID     string
	Resource     string
	Scopes       []string
	ExpiresAt    int64
}

// SessionUser represents an already-authenticated Homebox browser session.
type SessionUser struct {
	Email string
	Token string
}

// Authenticator bridges the OAuth provider to Homebox's real user auth layer.
type Authenticator interface {
	// Login verifies credentials and returns a new session dedicated to the
	// MCP grant.
	Login(ctx context.Context, email, password string) (token string, err error)
	SessionFromRequest(ctx context.Context, cookieToken string) (*SessionUser, bool)
	// NewGrantSession creates a session dedicated to an MCP grant for the user
	// signed in with cookieToken, so logging out of the browser does not end it.
	NewGrantSession(ctx context.Context, cookieToken string) (token string, err error)
	// RenewSession extends a grant's session. It reports false when the session
	// has expired or been revoked, and never revives one.
	RenewSession(ctx context.Context, token string) (bool, error)
}

type codeEntry struct {
	PendingRequest
	hbToken   string
	expiresAt time.Time
}

// Provider is an OAuth 2.0 authorization server provider backed by real Homebox
// user sessions. Only short-lived unredeemed authorization codes are kept in
// memory; access/refresh tokens are AES-256-GCM sealed with a key derived from
// HBOX_AUTH_API_KEY_PEPPER.
type Provider struct {
	Key []byte

	mu    sync.Mutex
	codes map[string]codeEntry
}

// NewProvider constructs a Provider keyed from secret (HBOX_AUTH_API_KEY_PEPPER).
func NewProvider(secret string) *Provider {
	return &Provider{
		Key:   DeriveKey(secret),
		codes: make(map[string]codeEntry),
	}
}

func (p *Provider) clientSecret(clientID string) string {
	return MAC("client secret "+clientID, p.Key)
}

func (p *Provider) clientHash(clientID string) string {
	return MAC(clientID, p.Key)
}

func (p *Provider) buildClientInfo(clientID string, redirectURIs []string, clientName, authMethod string) *ClientInfo {
	info := &ClientInfo{
		ClientID:                clientID,
		RedirectURIs:            redirectURIs,
		ClientName:              clientName,
		TokenEndpointAuthMethod: authMethod,
	}
	if authMethod != "none" {
		zero := int64(0)
		info.ClientSecret = p.clientSecret(clientID)
		info.ClientSecretExpiresAt = &zero
	}
	return info
}

func validateClientMetadata(meta ClientMetadata) error {
	if len(meta.RedirectURIs) < 1 || len(meta.RedirectURIs) > maxRedirectURIs {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: fmt.Sprintf("redirect_uris must list 1 to %d URIs", maxRedirectURIs),
			Status:      400,
		}
	}
	for _, uri := range meta.RedirectURIs {
		u, err := url.Parse(uri)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return &OAuthError{
				Code:        errCodeInvalidClientMetadata,
				Description: "redirect_uris must be valid URLs",
				Status:      400,
			}
		}
		secure := u.Scheme == "https" || (u.Scheme == "http" && loopbackHosts[u.Hostname()])
		if !secure || len(uri) > maxRedirectURILength {
			return &OAuthError{
				Code:        errCodeInvalidClientMetadata,
				Description: "redirect_uris must be short HTTPS or loopback URLs",
				Status:      400,
			}
		}
	}
	if len(meta.ClientName) > maxClientNameLength {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: fmt.Sprintf("client_name must be at most %d characters", maxClientNameLength),
			Status:      400,
		}
	}
	return nil
}

// RegisterClient validates metadata and returns a stateless signed client registration.
func (p *Provider) RegisterClient(meta ClientMetadata) (*ClientInfo, error) {
	if err := validateClientMetadata(meta); err != nil {
		return nil, err
	}
	authMethod := "client_secret_post"
	if meta.TokenEndpointAuthMethod == "none" {
		authMethod = "none"
	}
	data := map[string]any{
		"redirect_uris":              meta.RedirectURIs,
		"token_endpoint_auth_method": authMethod,
	}
	if meta.ClientName != "" {
		data["client_name"] = meta.ClientName
	}
	clientID := Sign(TokenClient, data, p.Key, nil)
	info := p.buildClientInfo(clientID, meta.RedirectURIs, meta.ClientName, authMethod)
	info.GrantTypes = meta.GrantTypes
	info.ResponseTypes = meta.ResponseTypes
	return info, nil
}

// GetClient verifies a stateless client_id and reconstructs its ClientInfo.
func (p *Provider) GetClient(clientID string) (*ClientInfo, bool) {
	data, ok := Verify(TokenClient, clientID, p.Key)
	if !ok {
		return nil, false
	}
	rawURIs, _ := data["redirect_uris"].([]any)
	uris := make([]string, 0, len(rawURIs))
	for _, u := range rawURIs {
		if s, ok := u.(string); ok {
			uris = append(uris, s)
		}
	}
	clientName, _ := data["client_name"].(string)
	authMethod, _ := data["token_endpoint_auth_method"].(string)
	return p.buildClientInfo(clientID, uris, clientName, authMethod), true
}

// SignPendingRequest signs an in-flight authorization request.
func (p *Provider) SignPendingRequest(req PendingRequest) string {
	ttl := signInTTLSeconds
	data := map[string]any{
		"clientId":      req.ClientID,
		"redirectUri":   req.RedirectURI,
		"codeChallenge": req.CodeChallenge,
		"resource":      req.Resource,
		"scope":         strings.Join(req.Scopes, " "),
	}
	if req.State != "" {
		data["state"] = req.State
	}
	if req.Binding != "" {
		data["binding"] = req.Binding
	}
	return Sign(TokenRequest, data, p.Key, &ttl)
}

// VerifyPendingRequest validates a signed PendingRequest token.
func (p *Provider) VerifyPendingRequest(token string) (*PendingRequest, bool) {
	data, ok := Verify(TokenRequest, token, p.Key)
	if !ok {
		return nil, false
	}
	cid, _ := data["clientId"].(string)
	ruri, _ := data["redirectUri"].(string)
	cc, _ := data["codeChallenge"].(string)
	res, _ := data["resource"].(string)
	rawScope, _ := data["scope"].(string)
	scopes, validScopes := parseTokenScopes(rawScope)
	state, _ := data["state"].(string)
	binding, _ := data["binding"].(string)
	if cid == "" || ruri == "" || cc == "" || res == "" || !validScopes {
		return nil, false
	}
	return &PendingRequest{
		ClientID:      cid,
		RedirectURI:   ruri,
		CodeChallenge: cc,
		Resource:      res,
		Scopes:        scopes,
		State:         state,
		Binding:       binding,
	}, true
}

// IssueCode creates and stores a short-lived single-use authorization code bound
// to an authenticated Homebox session token.
func (p *Provider) IssueCode(req PendingRequest, hbToken string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for k, e := range p.codes {
		if !e.expiresAt.After(now) {
			delete(p.codes, k)
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	code := base64.RawURLEncoding.EncodeToString(buf)
	p.codes[code] = codeEntry{
		PendingRequest: req,
		hbToken:        hbToken,
		expiresAt:      now.Add(codeTTL),
	}
	return code
}

func randomID() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func (p *Provider) issueTokens(clientHash, resource, hbToken string, scopes []string) TokenResponse {
	accessTTL := accessTTLSeconds
	refreshTTL := refreshTTLSeconds
	scope := strings.Join(scopes, " ")
	return TokenResponse{
		TokenType:    "Bearer",
		ExpiresIn:    accessTTL,
		AccessToken:  Seal(TokenAccess, map[string]any{"client": clientHash, "resource": resource, "scope": scope, "hb": hbToken, "id": randomID()}, p.Key, &accessTTL),
		RefreshToken: Seal(TokenRefresh, map[string]any{"client": clientHash, "resource": resource, "scope": scope, "hb": hbToken, "id": randomID()}, p.Key, &refreshTTL),
		Scope:        scope,
	}
}

func verifyPKCES256(verifier, challenge string) bool {
	if verifier == "" || challenge == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return SafeEqual(computed, challenge)
}

// ExchangeAuthorizationCode redeems an authorization code with PKCE verification.
func (p *Provider) ExchangeAuthorizationCode(client *ClientInfo, code, codeVerifier, redirectURI, requestedResource string) (*TokenResponse, error) {
	p.mu.Lock()
	entry, ok := p.codes[code]
	if !ok || entry.ClientID != client.ClientID || !entry.expiresAt.After(time.Now()) {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired authorization code", Status: 400}
	}
	if redirectURI != "" && redirectURI != entry.RedirectURI {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "redirect_uri does not match the authorization request", Status: 400}
	}
	if requestedResource != "" && requestedResource != entry.Resource {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Unknown resource", Status: 400}
	}
	if !verifyPKCES256(codeVerifier, entry.CodeChallenge) {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid code_verifier", Status: 400}
	}
	delete(p.codes, code)
	p.mu.Unlock()

	resp := p.issueTokens(p.clientHash(client.ClientID), entry.Resource, entry.hbToken, entry.Scopes)
	return &resp, nil
}

type refreshGrant struct {
	clientHash, resource, hbToken string
	scopes                        []string
}

func (p *Provider) openRefreshToken(client *ClientInfo, refreshToken, requestedResource string) (*refreshGrant, error) {
	grant, ok := Open(TokenRefresh, refreshToken, p.Key)
	if !ok {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired refresh token", Status: 400}
	}
	gc, _ := grant["client"].(string)
	gr, _ := grant["resource"].(string)
	hb, _ := grant["hb"].(string)
	rawScope, _ := grant["scope"].(string)
	scopes, validScopes := parseTokenScopes(rawScope)
	if gc != p.clientHash(client.ClientID) || hb == "" || gr == "" || !validScopes {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired refresh token", Status: 400}
	}
	if requestedResource != "" && requestedResource != gr {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Unknown resource", Status: 400}
	}
	return &refreshGrant{clientHash: gc, resource: gr, hbToken: hb, scopes: scopes}, nil
}

// RefreshSessionToken returns the Homebox session wrapped by a valid refresh
// token, so the caller can check it is still alive before exchanging.
func (p *Provider) RefreshSessionToken(client *ClientInfo, refreshToken, requestedResource string) (string, error) {
	grant, err := p.openRefreshToken(client, refreshToken, requestedResource)
	if err != nil {
		return "", err
	}
	return grant.hbToken, nil
}

// ExchangeRefreshToken validates a sealed refresh token and mints a fresh pair.
func (p *Provider) ExchangeRefreshToken(client *ClientInfo, refreshToken, requestedResource string) (*TokenResponse, error) {
	grant, err := p.openRefreshToken(client, refreshToken, requestedResource)
	if err != nil {
		return nil, err
	}
	resp := p.issueTokens(grant.clientHash, grant.resource, grant.hbToken, grant.scopes)
	return &resp, nil
}

// VerifyAccessToken decrypts and validates a bearer OAuth access token.
// If expectedResource is non-empty, the token's resource claim must match it.
func (p *Provider) VerifyAccessToken(token, expectedResource string) (*AuthInfo, error) {
	grant, ok := Open(TokenAccess, token, p.Key)
	if !ok {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	gr, _ := grant["resource"].(string)
	hb, _ := grant["hb"].(string)
	rawScope, _ := grant["scope"].(string)
	scopes, validScopes := parseTokenScopes(rawScope)
	if hb == "" || gr == "" || !validScopes {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	if expectedResource != "" && gr != expectedResource {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	cid, _ := grant["client"].(string)
	var exp int64
	if e, ok := grant["exp"].(float64); ok {
		exp = int64(e)
	}
	return &AuthInfo{
		HomeboxToken: hb,
		ClientID:     cid,
		Resource:     gr,
		Scopes:       scopes,
		ExpiresAt:    exp,
	}, nil
}

// ExtractBearerToken parses an Authorization header value for a Bearer token.
func ExtractBearerToken(header string) string {
	parts := strings.Fields(header)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

// AsOAuthError returns err as *OAuthError if it is one.
func AsOAuthError(err error) (*OAuthError, bool) {
	var oe *OAuthError
	if errors.As(err, &oe) {
		return oe, true
	}
	return nil, false
}
