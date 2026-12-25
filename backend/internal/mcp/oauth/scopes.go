package oauth

import (
	"context"
	"fmt"
	"strings"
)

const (
	ScopeInventoryRead   = "inventory:read"
	ScopeInventoryWrite  = "inventory:write"
	ScopeInventoryDelete = "inventory:delete"
	ScopeAccountRead     = "account:read"
	ScopeAccountWrite    = "account:write"
	ScopeGroupsRead      = "groups:read"
	ScopeGroupsWrite     = "groups:write"
	ScopeGroupsDelete    = "groups:delete"
	ScopeNotifiersRead   = "notifiers:read"
	ScopeNotifiersWrite  = "notifiers:write"
	ScopeNotifiersDelete = "notifiers:delete"
)

var supportedScopes = []string{
	ScopeInventoryRead,
	ScopeInventoryWrite,
	ScopeInventoryDelete,
	ScopeAccountRead,
	ScopeAccountWrite,
	ScopeGroupsRead,
	ScopeGroupsWrite,
	ScopeGroupsDelete,
	ScopeNotifiersRead,
	ScopeNotifiersWrite,
	ScopeNotifiersDelete,
}

var scopeDescriptions = map[string]string{
	ScopeInventoryRead:   "View inventory records, attachments, reports, and labels.",
	ScopeInventoryWrite:  "View, create, and update inventory records and attachments.",
	ScopeInventoryDelete: "View, modify, and permanently delete inventory records and attachments.",
	ScopeAccountRead:     "View your Homebox account profile.",
	ScopeAccountWrite:    "View and update your profile, change your password, or register invited users.",
	ScopeGroupsRead:      "View your Homebox groups, members, invitations, and statistics.",
	ScopeGroupsWrite:     "View, create, and update groups; manage members and invitations.",
	ScopeGroupsDelete:    "View, manage, and permanently delete groups, memberships, invitations, and their inventory.",
	ScopeNotifiersRead:   "View notification services and their configured destination URLs.",
	ScopeNotifiersWrite:  "View, create, update, and test notification services and destination URLs.",
	ScopeNotifiersDelete: "View, create, update, test, and delete notification services and destination URLs.",
}

// SupportedScopes returns the OAuth scopes advertised by this authorization server.
func SupportedScopes() []string {
	return append([]string(nil), supportedScopes...)
}

// ParseRequestedScopes validates and canonicalizes an authorization request's
// space-delimited scope. Omitted scope is deliberately read-only.
func ParseRequestedScopes(raw string) ([]string, error) {
	requested := strings.Fields(raw)
	if len(requested) == 0 {
		return []string{ScopeInventoryRead}, nil
	}
	return canonicalScopes(requested)
}

// ParseSelectedScopes validates and canonicalizes an explicit scope selection
// submitted from the consent page. At least one valid scope is required.
func ParseSelectedScopes(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return nil, fmt.Errorf("at least one scope must be selected")
	}
	return canonicalScopes(requested)
}

// parseTokenScopes rejects tokens without an explicit valid scope claim. This
// intentionally invalidates grants issued before scope enforcement existed.
func parseTokenScopes(raw string) ([]string, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, false
	}
	scopes, err := canonicalScopes(strings.Fields(raw))
	return scopes, err == nil
}

func canonicalScopes(requested []string) ([]string, error) {
	wanted := make(map[string]bool, len(requested))
	for _, scope := range requested {
		wanted[scope] = true
	}

	out := make([]string, 0, len(wanted))
	for _, scope := range supportedScopes {
		if wanted[scope] {
			out = append(out, scope)
			delete(wanted, scope)
		}
	}
	for scope := range wanted {
		return nil, fmt.Errorf("unsupported scope %q", scope)
	}
	return out, nil
}

// ScopeDescription returns the user-facing consent description for scope.
func ScopeDescription(scope string) string {
	return scopeDescriptions[scope]
}

// ScopeAllows reports whether granted scopes include required. Delete scopes
// include write/read access, and write scopes include read access in the same domain.
func ScopeAllows(granted []string, required string) bool {
	for _, scope := range granted {
		if scope == required {
			return true
		}
		switch required {
		case ScopeInventoryRead:
			if scope == ScopeInventoryWrite || scope == ScopeInventoryDelete {
				return true
			}
		case ScopeInventoryWrite:
			if scope == ScopeInventoryDelete {
				return true
			}
		case ScopeAccountRead:
			if scope == ScopeAccountWrite {
				return true
			}
		case ScopeGroupsRead:
			if scope == ScopeGroupsWrite || scope == ScopeGroupsDelete {
				return true
			}
		case ScopeGroupsWrite:
			if scope == ScopeGroupsDelete {
				return true
			}
		case ScopeNotifiersRead:
			if scope == ScopeNotifiersWrite || scope == ScopeNotifiersDelete {
				return true
			}
		case ScopeNotifiersWrite:
			if scope == ScopeNotifiersDelete {
				return true
			}
		}
	}
	return false
}

type grantScopesKey struct{}

// WithGrantScopes marks a request as an OAuth-delegated request with its scopes.
func WithGrantScopes(ctx context.Context, scopes []string) context.Context {
	return context.WithValue(ctx, grantScopesKey{}, append([]string(nil), scopes...))
}

// GrantScopesFromContext returns the scopes and whether the request uses an
// OAuth delegation. Direct Homebox sessions and API keys have no such marker.
func GrantScopesFromContext(ctx context.Context) ([]string, bool) {
	scopes, ok := ctx.Value(grantScopesKey{}).([]string)
	return append([]string(nil), scopes...), ok
}
