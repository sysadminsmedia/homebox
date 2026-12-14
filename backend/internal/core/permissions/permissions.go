// Package permissions is the catalogue of RBAC permissions and built-in roles.
//
// A role holds a flat list of permission keys. Global keys apply to the
// instance (user administration, creating collections); collection keys apply
// inside a collection the user reaches through a membership role, a role grant
// or collections.manage_all. The package is dependency-free so that the data,
// service and web layers can all share it.
package permissions

import (
	"slices"
	"sort"

	"github.com/google/uuid"
)

// Permission is a single permission key.
type Permission string

// Scope tells where a permission applies.
type Scope string

const (
	ScopeGlobal     Scope = "global"
	ScopeCollection Scope = "collection"
)

// Global permissions.
const (
	UsersView            Permission = "users.view"
	UsersManage          Permission = "users.manage"
	RolesManage          Permission = "roles.manage"
	CollectionsCreate    Permission = "collections.create"
	CollectionsManageAll Permission = "collections.manage_all"
)

// Collection permissions.
const (
	CollectionView    Permission = "collection.view"
	CollectionEdit    Permission = "collection.edit"
	CollectionDelete  Permission = "collection.delete"
	CollectionMembers Permission = "collection.members"
	ItemsView         Permission = "items.view"
	ItemsCreate       Permission = "items.create"
	ItemsEdit         Permission = "items.edit"
	ItemsMove         Permission = "items.move"
	ItemsDelete       Permission = "items.delete"
	LabelsCreate      Permission = "labels.create"
	LabelsPrint       Permission = "labels.print"
	DataImport        Permission = "data.import"
	DataExport        Permission = "data.export"
)

// Definition describes a permission for the API and the UI.
type Definition struct {
	Key   Permission `json:"key"`
	Scope Scope      `json:"scope"`
	Group string     `json:"group"`
}

// Catalogue lists every permission in display order.
var Catalogue = []Definition{
	{UsersView, ScopeGlobal, "administration"},
	{UsersManage, ScopeGlobal, "administration"},
	{RolesManage, ScopeGlobal, "administration"},
	{CollectionsCreate, ScopeGlobal, "collections"},
	{CollectionsManageAll, ScopeGlobal, "collections"},
	{CollectionView, ScopeCollection, "collection"},
	{CollectionEdit, ScopeCollection, "collection"},
	{CollectionDelete, ScopeCollection, "collection"},
	{CollectionMembers, ScopeCollection, "collection"},
	{ItemsView, ScopeCollection, "items"},
	{ItemsCreate, ScopeCollection, "items"},
	{ItemsEdit, ScopeCollection, "items"},
	{ItemsMove, ScopeCollection, "items"},
	{ItemsDelete, ScopeCollection, "items"},
	{LabelsCreate, ScopeCollection, "labels"},
	{LabelsPrint, ScopeCollection, "labels"},
	{DataImport, ScopeCollection, "data"},
	{DataExport, ScopeCollection, "data"},
}

var scopes = func() map[Permission]Scope {
	m := make(map[Permission]Scope, len(Catalogue))
	for _, d := range Catalogue {
		m[d.Key] = d.Scope
	}
	return m
}()

// Valid reports whether p is a known permission.
func Valid(p Permission) bool {
	_, ok := scopes[p]
	return ok
}

// ScopeOf returns the scope of p, or "" for unknown keys.
func ScopeOf(p Permission) Scope {
	return scopes[p]
}

// All returns every permission key.
func All() []Permission {
	out := make([]Permission, len(Catalogue))
	for i, d := range Catalogue {
		out[i] = d.Key
	}
	return out
}

// AllCollection returns every collection-scoped permission key.
func AllCollection() []Permission {
	out := make([]Permission, 0, len(Catalogue))
	for _, d := range Catalogue {
		if d.Scope == ScopeCollection {
			out = append(out, d.Key)
		}
	}
	return out
}

// Built-in role keys.
const (
	RoleKeyAdmin   = "admin"
	RoleKeyManager = "manager"
	RoleKeyUser    = "user"
	RoleKeyViewer  = "viewer"
)

// Fixed IDs of the built-in roles. The migrations insert the roles with these
// IDs so that backfills can reference them.
var (
	RoleIDAdmin   = uuid.MustParse("3f1b6a2e-7c41-4d6a-9a51-000000000001")
	RoleIDManager = uuid.MustParse("3f1b6a2e-7c41-4d6a-9a51-000000000002")
	RoleIDUser    = uuid.MustParse("3f1b6a2e-7c41-4d6a-9a51-000000000003")
	RoleIDViewer  = uuid.MustParse("3f1b6a2e-7c41-4d6a-9a51-000000000004")
)

// SystemRole describes a built-in role.
type SystemRole struct {
	ID          uuid.UUID
	Key         string
	Name        string
	Description string
	Permissions []Permission
}

// SystemRoles are seeded on every start if missing. Only the Administrator's
// permissions are fixed; the others are defaults an administrator may edit.
var SystemRoles = []SystemRole{
	{
		ID:          RoleIDAdmin,
		Key:         RoleKeyAdmin,
		Name:        "Administrator",
		Description: "Full access to the instance, all users and all collections.",
		Permissions: All(),
	},
	{
		ID:          RoleIDManager,
		Key:         RoleKeyManager,
		Name:        "Manager",
		Description: "Creates collections and fully manages the collections they belong to.",
		Permissions: []Permission{
			UsersView, CollectionsCreate,
			CollectionView, CollectionEdit, CollectionDelete, CollectionMembers,
			ItemsView, ItemsCreate, ItemsEdit, ItemsMove, ItemsDelete,
			LabelsCreate, LabelsPrint, DataImport, DataExport,
		},
	},
	{
		ID:          RoleIDUser,
		Key:         RoleKeyUser,
		Name:        "User",
		Description: "Works with the inventory of the collections they belong to.",
		Permissions: []Permission{
			CollectionView,
			ItemsView, ItemsCreate, ItemsEdit, ItemsMove, ItemsDelete,
			LabelsCreate, LabelsPrint, DataExport,
		},
	},
	{
		ID:          RoleIDViewer,
		Key:         RoleKeyViewer,
		Name:        "Viewer",
		Description: "Read-only access to the collections they belong to.",
		Permissions: []Permission{
			CollectionView, ItemsView, LabelsPrint,
		},
	},
}

// SystemRoleByKey returns the built-in role with key, or nil.
func SystemRoleByKey(key string) *SystemRole {
	for i := range SystemRoles {
		if SystemRoles[i].Key == key {
			return &SystemRoles[i]
		}
	}
	return nil
}

// Set is an immutable-by-convention set of permissions.
type Set map[Permission]struct{}

// NewSet builds a set from keys, dropping unknown ones.
func NewSet(keys ...Permission) Set {
	s := make(Set, len(keys))
	for _, k := range keys {
		if Valid(k) {
			s[k] = struct{}{}
		}
	}
	return s
}

// FromStrings builds a set from raw strings, dropping unknown keys.
func FromStrings(keys []string) Set {
	s := make(Set, len(keys))
	for _, k := range keys {
		if p := Permission(k); Valid(p) {
			s[p] = struct{}{}
		}
	}
	return s
}

// Has reports whether every p is in the set.
func (s Set) Has(ps ...Permission) bool {
	for _, p := range ps {
		if _, ok := s[p]; !ok {
			return false
		}
	}
	return true
}

// HasAny reports whether any p is in the set.
func (s Set) HasAny(ps ...Permission) bool {
	for _, p := range ps {
		if _, ok := s[p]; ok {
			return true
		}
	}
	return false
}

// Add adds all permissions of o to s.
func (s Set) Add(o Set) {
	for p := range o {
		s[p] = struct{}{}
	}
}

// Filter returns the subset of s in scope.
func (s Set) Filter(scope Scope) Set {
	out := make(Set, len(s))
	for p := range s {
		if ScopeOf(p) == scope {
			out[p] = struct{}{}
		}
	}
	return out
}

// Contains reports whether s holds every permission of o.
func (s Set) Contains(o Set) bool {
	for p := range o {
		if _, ok := s[p]; !ok {
			return false
		}
	}
	return true
}

// Missing returns the permissions of o not in s, sorted.
func (s Set) Missing(o Set) []string {
	var out []string
	for p := range o {
		if _, ok := s[p]; !ok {
			out = append(out, string(p))
		}
	}
	sort.Strings(out)
	return out
}

// Strings returns the keys in catalogue order.
func (s Set) Strings() []string {
	out := make([]string, 0, len(s))
	for _, d := range Catalogue {
		if _, ok := s[d.Key]; ok {
			out = append(out, string(d.Key))
		}
	}
	return out
}

// Normalize validates raw keys and returns them deduplicated in catalogue
// order, plus the unknown keys.
func Normalize(keys []string) (valid []string, unknown []string) {
	set := FromStrings(keys)
	for _, k := range keys {
		if !Valid(Permission(k)) && !slices.Contains(unknown, k) {
			unknown = append(unknown, k)
		}
	}
	return set.Strings(), unknown
}

// CanManageCollection reports whether a set lets its holder administer a
// collection's membership. Used to keep the legacy owner flag in sync and to
// protect the last manager of a collection.
func CanManageCollection(s Set) bool {
	return s.Has(CollectionMembers)
}
