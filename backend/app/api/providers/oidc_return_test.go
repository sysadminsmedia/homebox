package providers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSafeReturnPath(t *testing.T) {
	const subPath = "/box/"
	tests := []struct {
		name, base, raw, want string
	}{
		{"item page", "/", "/item/abc", "/item/abc"},
		{"keeps query", "/", "/items?q=a%20b", "/items?q=a%20b"},
		{"keeps escaping", "/", "/a/caf%C3%A9", "/a/caf%C3%A9"},
		{"drops fragment", "/", "/item/abc#top", "/item/abc"},
		{"trailing slash", "/", "/item/abc/", "/item/abc/"},
		{"under app base", subPath, "/box/item/abc", "/box/item/abc"},
		{"empty", "/", "", ""},
		{"login page", "/", "/", ""},
		{"login page under base", subPath, "/box/", ""},
		{"outside app base", subPath, "/item/abc", ""},
		{"app base prefix only", subPath, "/boxes/abc", ""},
		{"relative", "/", "item/abc", ""},
		{"absolute url", "/", "https://evil.example/x", ""},
		{"scheme relative", "/", "//evil.example/x", ""},
		{"backslash", "/", `/\evil.example`, ""},
		{"escaped backslash", "/", "/%5Cevil.example", ""},
		{"escaped slash", "/", "/%2Fevil.example", ""},
		{"javascript", "/", "javascript:alert(1)", ""},
		{"newline", "/", "/item/a\r\nX: y", ""},
		{"tab", "/", "/\t/evil.example", ""},
		{"dot segments", subPath, "/box/../evil", ""},
		{"escaped dot segments", subPath, "/box/%2e%2e/evil", ""},
		{"api", "/", "/api/v1/users/logout", ""},
		{"api under base", subPath, "/box/api/v1/users/login/oidc", ""},
		{"too long", "/", "/" + strings.Repeat("a", maxReturnPathLen), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, safeReturnPath(tt.base, tt.raw))
		})
	}
}
