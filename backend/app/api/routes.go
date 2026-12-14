package main

import (
	"embed"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	httpSwagger "github.com/swaggo/http-swagger/v2" // http-swagger middleware
	"github.com/sysadminsmedia/homebox/backend/app/api/handlers/debughandlers"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	docs "github.com/sysadminsmedia/homebox/backend/app/api/static/docs"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const prefix = "/api"

var (
	ErrDir = errors.New("path is dir")

	//go:embed all:static/public/*
	public embed.FS
)

func (a *app) debugRouter() *http.ServeMux {
	dbg := http.NewServeMux()
	debughandlers.New(dbg)

	return dbg
}

// swaggerDocHandler serves the OpenAPI document, rewriting its `host` so the
// Swagger UI's "Base URL" reflects the instance actually being used rather than
// a value baked in at build time.
//
// That host is the target of every "Try it out" request the Swagger UI issues,
// Authorization header included, and this route is unauthenticated. Honoring a
// raw X-Forwarded-Host therefore let any unauthenticated client mint a spec
// pointing wherever they liked; behind a cache that does not key on that header,
// the poisoned document would then be served to operators. Defer to
// SecureBaseURL, which prefers the operator's configured hostname and accepts
// X-Forwarded-Host only under TrustProxy, and only after validation. The
// fallback is r.Host, which caches already key on.
func (a *app) swaggerDocHandler(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if trusted := v1.SecureBaseURL(r, &a.conf.Options); trusted != "" {
		if u, err := url.Parse(trusted); err == nil && u.Host != "" {
			host = u.Host
		}
	}

	spec := *docs.SwaggerInfo
	spec.Host = host
	doc := spec.ReadDoc()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(doc))
}

// registerRoutes registers all the routes for the API
func (a *app) mountRoutes(r *chi.Mux, chain *errchain.ErrChain, repos *repo.AllRepos) {
	registerMimes()

	base := a.conf.Web.AppBase

	r.Get(base+"swagger/doc.json", a.swaggerDocHandler)

	r.Get(base+"swagger/*", httpSwagger.Handler(
		httpSwagger.URL(base+"swagger/doc.json"),
	))

	// =========================================================================
	// API Version 1

	v1Ctrl := v1.NewControllerV1(
		a.services,
		a.repos,
		a.bus,
		a.conf,
		v1.WithMaxUploadSize(a.conf.Web.MaxUploadSize),
		v1.WithMaxImportSize(a.conf.Web.MaxImportSize),
		v1.WithMaxParseMemory(a.conf.Web.MaxParseMemory),
		v1.WithRegistration(a.conf.Options.AllowRegistration),
		v1.WithDemoStatus(a.conf.Demo), // Disable Password Change in Demo Mode
		v1.WithURL(fmt.Sprintf("%s:%s", a.conf.Web.Host, a.conf.Web.Port)),
	)

	r.Route(strings.TrimRight(base, "/")+prefix+"/v1", func(r chi.Router) {
		r.Get("/status", chain.ToHandlerFunc(v1Ctrl.HandleBase(func() bool { return true }, v1.Build{
			Version:   version,
			Commit:    commit,
			BuildTime: buildTime,
		})))

		r.Get("/currencies", chain.ToHandlerFunc(v1Ctrl.HandleCurrency()))

		providers := []v1.AuthProvider{
			providers.NewLocalProvider(a.services.User),
		}

		r.Post("/users/register", chain.ToHandlerFunc(v1Ctrl.HandleUserRegistration(), a.mwRegisterRateLimit))
		r.Post("/users/login", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogin(providers...), a.mwAuthRateLimit))
		r.Post("/users/forgot-password", chain.ToHandlerFunc(v1Ctrl.HandleForgotPassword(), a.mwAuthRateLimit))
		r.Post("/users/reset-password", chain.ToHandlerFunc(v1Ctrl.HandleResetPassword(), a.mwAuthRateLimit))
		r.Post("/users/token-exchange", chain.ToHandlerFunc(v1Ctrl.HandleTokenExchange(), a.mwAuthRateLimit))

		if a.conf.OIDC.Enabled {
			r.Get("/users/login/oidc", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLogin(), a.mwAuthRateLimit))
			r.Get("/users/login/oidc/callback", chain.ToHandlerFunc(v1Ctrl.HandleOIDCCallback(), a.mwAuthRateLimit))
		}

		// selfMW authenticates without selecting a collection. Account routes
		// use it so that accounts without any collection (allowed under RBAC)
		// can still manage themselves, sign out and accept invitations.
		selfMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
		}

		userMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
		}

		// accountMW / selfAccountMW additionally refuse tokens issued by
		// workload identity federation. Use them for anything that creates or
		// manages credentials or sessions, changes the account, or manages
		// collection membership: a workload acting as a user gets its
		// inventory, not its account. Clipped so later appends never share a
		// backing array.
		accountMW := slices.Clip(append(slices.Clone(userMW), a.mwDenyWorkloadIdentity))
		selfAccountMW := slices.Clip(append(slices.Clone(selfMW), a.mwDenyWorkloadIdentity))

		// perm / accountPerm require collection permissions in the tenant
		// collection (see docs: RBAC permission matrix).
		perm := func(ps ...permissions.Permission) []errchain.Middleware {
			return append(slices.Clone(userMW), a.mwPerm(ps...))
		}
		accountPerm := func(ps ...permissions.Permission) []errchain.Middleware {
			return append(slices.Clone(accountMW), a.mwPerm(ps...))
		}
		// global requires instance-wide permissions; no collection is selected.
		global := func(ps ...permissions.Permission) []errchain.Middleware {
			return append(slices.Clone(selfAccountMW), a.mwGlobalPerm(ps...))
		}

		r.Get("/ws/events", chain.ToHandlerFunc(v1Ctrl.HandleCacheWS(), append([]errchain.Middleware{a.mwAllowQuerySessionToken}, userMW...)...))

		// User management endpoints
		r.Get("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelf(), selfMW...))
		r.Put("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfUpdate(), selfAccountMW...))
		r.Delete("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfDelete(), selfAccountMW...))
		r.Get("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsGet(), selfMW...))
		r.Put("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsUpdate(), selfMW...))
		r.Post("/users/logout", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogout(), selfAccountMW...))
		r.Post("/users/logout/all", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogoutAll(), selfAccountMW...))
		r.Get("/users/refresh", chain.ToHandlerFunc(v1Ctrl.HandleAuthRefresh(), selfAccountMW...))
		r.Put("/users/self/change-password", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfChangePassword(), selfAccountMW...))
		// Linking and unlinking an SSO identity both check the current password, so
		// they share the auth rate limit to slow guessing with a stolen session.
		r.Post("/users/self/oidc/link", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLinkStart(), append(selfAccountMW, a.mwAuthRateLimit)...))
		r.Post("/users/self/oidc/unlink", chain.ToHandlerFunc(v1Ctrl.HandleOIDCUnlink(), append(selfAccountMW, a.mwAuthRateLimit)...))

		// User API keys (static tokens that authenticate as the owning user)
		r.Get("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeysList(), selfAccountMW...))
		r.Post("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyCreate(), selfAccountMW...))
		r.Delete("/users/self/api-keys/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyDelete(), selfAccountMW...))

		// Workload identity federation: trust rules that let an external
		// workload exchange its OIDC token for a short-lived token.
		r.Get("/users/self/federated-credentials/config", chain.ToHandlerFunc(v1Ctrl.HandleWorkloadIdentityConfig(), selfAccountMW...))
		r.Get("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialsList(), selfAccountMW...))
		r.Post("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialCreate(), selfAccountMW...))
		r.Delete("/users/self/federated-credentials/{id}", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialDelete(), selfAccountMW...))

		// Administration (global permissions, no collection selected)
		r.Get("/admin/permissions", chain.ToHandlerFunc(v1Ctrl.HandleAdminPermissions(), selfMW...))
		r.Get("/roles", chain.ToHandlerFunc(v1Ctrl.HandleRolesGetAll(), selfMW...))
		r.Get("/admin/users", chain.ToHandlerFunc(v1Ctrl.HandleAdminUsersGetAll(), global(permissions.UsersView)...))
		r.Post("/admin/users", chain.ToHandlerFunc(v1Ctrl.HandleAdminUserInvite(), global(permissions.UsersManage)...))
		r.Get("/admin/users/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAdminUserGet(), global(permissions.UsersView)...))
		r.Put("/admin/users/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAdminUserUpdate(), global(permissions.UsersManage)...))
		r.Delete("/admin/users/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAdminUserDelete(), global(permissions.UsersManage)...))
		r.Post("/admin/roles", chain.ToHandlerFunc(v1Ctrl.HandleRoleCreate(), global(permissions.RolesManage)...))
		r.Put("/admin/roles/{id}", chain.ToHandlerFunc(v1Ctrl.HandleRoleUpdate(), global(permissions.RolesManage)...))
		r.Delete("/admin/roles/{id}", chain.ToHandlerFunc(v1Ctrl.HandleRoleDelete(), global(permissions.RolesManage)...))

		// Group management endpoints
		r.Get("/groups/all", chain.ToHandlerFunc(v1Ctrl.HandleGroupsGetAll(), selfMW...))
		r.Post("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupCreate(), global(permissions.CollectionsCreate)...))
		r.Get("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupGet(), perm(permissions.CollectionView)...))
		r.Put("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupUpdate(), accountPerm(permissions.CollectionEdit)...))
		r.Delete("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupDelete(), accountPerm(permissions.CollectionDelete)...))

		r.Get("/groups/members", chain.ToHandlerFunc(v1Ctrl.HandleGroupMembersGetAll(), perm(permissions.CollectionView)...))
		r.Post("/groups/members", chain.ToHandlerFunc(v1Ctrl.HandleGroupMemberAdd(), accountPerm(permissions.CollectionMembers)...))
		r.Put("/groups/members/{user_id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupMemberUpdate(), accountPerm(permissions.CollectionMembers)...))
		// Members may always leave; removing others is checked by the service.
		r.Delete("/groups/members/{user_id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupMemberRemove(), accountPerm(permissions.CollectionView)...))

		r.Get("/groups/role-grants", chain.ToHandlerFunc(v1Ctrl.HandleGroupRoleGrantsGetAll(), perm(permissions.CollectionView)...))
		r.Post("/groups/role-grants", chain.ToHandlerFunc(v1Ctrl.HandleGroupRoleGrantCreate(), accountPerm(permissions.CollectionMembers)...))
		r.Delete("/groups/role-grants/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupRoleGrantDelete(), accountPerm(permissions.CollectionMembers)...))

		r.Get("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsGetAll(), accountPerm(permissions.CollectionMembers)...))
		r.Post("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsCreate(), accountPerm(permissions.CollectionMembers)...))
		r.Delete("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsDelete(), accountPerm(permissions.CollectionMembers)...))
		r.Post("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsAccept(), selfAccountMW...))

		// Collection export/import (group-scoped)
		r.Post("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsCreate(), perm(permissions.DataExport)...))
		r.Get("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsList(), perm(permissions.DataExport)...))
		r.Get("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportGet(), perm(permissions.DataExport)...))
		r.Get("/group/exports/{id}/download", chain.ToHandlerFunc(v1Ctrl.HandleExportDownload(), perm(permissions.DataExport)...))
		r.Delete("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportDelete(), perm(permissions.DataExport)...))
		r.Post("/group/import", chain.ToHandlerFunc(v1Ctrl.HandleCollectionImport(), perm(permissions.DataImport, permissions.CollectionEdit)...))

		r.Get("/groups/statistics", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatistics(), perm(permissions.CollectionView, permissions.ItemsView)...))
		r.Get("/groups/statistics/purchase-price", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsPriceOverTime(), perm(permissions.CollectionView, permissions.ItemsView)...))
		r.Get("/groups/statistics/locations", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsLocations(), perm(permissions.CollectionView, permissions.ItemsView)...))
		r.Get("/groups/statistics/tags", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsTags(), perm(permissions.CollectionView, permissions.ItemsView)...))

		// Action endpoints
		r.Post("/actions/ensure-asset-ids", chain.ToHandlerFunc(v1Ctrl.HandleEnsureAssetID(), perm(permissions.ItemsEdit)...))
		r.Post("/actions/zero-item-time-fields", chain.ToHandlerFunc(v1Ctrl.HandleItemDateZeroOut(), perm(permissions.ItemsEdit)...))
		r.Post("/actions/ensure-import-refs", chain.ToHandlerFunc(v1Ctrl.HandleEnsureImportRefs(), perm(permissions.ItemsEdit)...))
		r.Post("/actions/set-primary-photos", chain.ToHandlerFunc(v1Ctrl.HandleSetPrimaryPhotos(), perm(permissions.ItemsEdit)...))
		r.Post("/actions/create-missing-thumbnails", chain.ToHandlerFunc(v1Ctrl.HandleCreateMissingThumbnails(), perm(permissions.ItemsEdit)...))
		r.Post("/actions/wipe-inventory", chain.ToHandlerFunc(v1Ctrl.HandleWipeInventory(), perm(permissions.CollectionDelete)...))

		// Tags endpoints
		r.Get("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsGetAll(), perm(permissions.ItemsView)...))
		r.Post("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsCreate(), perm(permissions.ItemsEdit)...))
		r.Get("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagGet(), perm(permissions.ItemsView)...))
		r.Put("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagUpdate(), perm(permissions.ItemsEdit)...))
		r.Delete("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagDelete(), perm(permissions.ItemsEdit)...))

		// Entity Type endpoints
		r.Get("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeGetAll(), perm(permissions.ItemsView)...))
		r.Post("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeCreate(), perm(permissions.CollectionEdit)...))
		r.Put("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeUpdate(), perm(permissions.CollectionEdit)...))
		r.Delete("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeDelete(), perm(permissions.CollectionEdit)...))

		// Entity endpoints (primary)
		r.Get("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesGetAll(), perm(permissions.ItemsView)...))
		r.Post("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesCreate(), perm(permissions.ItemsCreate)...))
		r.Post("/entities/import", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesImport(), perm(permissions.DataImport)...))
		r.Get("/entities/export", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesExport(), perm(permissions.DataExport)...))
		r.Get("/entities/fields", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldNames(), perm(permissions.ItemsView)...))
		r.Get("/entities/fields/values", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldValues(), perm(permissions.ItemsView)...))
		r.Get("/entities/tree", chain.ToHandlerFunc(v1Ctrl.HandleLocationTreeQuery(), perm(permissions.ItemsView)...))

		r.Get("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityGet(), perm(permissions.ItemsView)...))
		r.Get("/entities/{id}/path", chain.ToHandlerFunc(v1Ctrl.HandleEntityFullPath(), perm(permissions.ItemsView)...))
		// Moving (parent/location change) additionally needs items.move; the
		// handlers check that against the stored entity.
		r.Put("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityUpdate(), perm(permissions.ItemsView)...))
		r.Patch("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityPatch(), perm(permissions.ItemsView)...))
		r.Delete("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityDelete(), perm(permissions.ItemsDelete)...))
		r.Post("/entities/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleEntityDuplicate(), perm(permissions.ItemsCreate)...))

		// Entity attachment endpoints
		r.Post("/entities/{id}/attachments", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentCreate(), perm(permissions.ItemsEdit)...))
		r.Post("/entities/{id}/attachments/external", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentExternalCreate(), perm(permissions.ItemsEdit)...))
		r.Put("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentUpdate(), perm(permissions.ItemsEdit)...))
		r.Delete("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentDelete(), perm(permissions.ItemsEdit)...))

		// Entity maintenance endpoints
		r.Get("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceLogGet(), perm(permissions.ItemsView)...))
		r.Post("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryCreate(), perm(permissions.ItemsEdit)...))

		r.Get("/assets/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAssetGet(), perm(permissions.ItemsView)...))

		// Entity Templates
		r.Get("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGetAll(), perm(permissions.ItemsView)...))
		r.Post("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreate(), perm(permissions.CollectionEdit)...))
		r.Get("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGet(), perm(permissions.ItemsView)...))
		r.Put("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesUpdate(), perm(permissions.CollectionEdit)...))
		r.Delete("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesDelete(), perm(permissions.CollectionEdit)...))
		r.Post("/templates/{id}/create-item", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreateItem(), perm(permissions.ItemsCreate)...))

		// Label Templates
		r.Get("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGetAll(), perm(permissions.LabelsPrint)...))
		r.Post("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesCreate(), perm(permissions.LabelsCreate)...))
		r.Get("/label-templates/presets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPresets(), perm(permissions.LabelsPrint)...))
		r.Get("/label-templates/barcode-formats", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesBarcodeFormats(), perm(permissions.LabelsPrint)...))
		r.Get("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGet(), perm(permissions.LabelsPrint)...))
		r.Put("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesUpdate(), perm(permissions.LabelsCreate)...))
		r.Delete("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDelete(), perm(permissions.LabelsCreate)...))
		r.Post("/label-templates/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDuplicate(), perm(permissions.LabelsCreate)...))
		r.Get("/label-templates/{id}/preview", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPreview(), perm(permissions.LabelsPrint)...))
		r.Post("/label-templates/{id}/render", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRender(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Post("/label-templates/{id}/print", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrint(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Post("/label-templates/{id}/render-assets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderAssets(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Post("/label-templates/{id}/render-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderLocations(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Post("/label-templates/{id}/print-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrintLocations(), perm(permissions.LabelsPrint, permissions.ItemsView)...))

		// Quick QR labels (P-touch tapes etc.), rendered as SVG, PNG or PDF
		r.Get("/labels/quick/presets", chain.ToHandlerFunc(v1Ctrl.HandleQuickLabelPresets(), perm(permissions.LabelsPrint)...))
		r.Post("/labels/quick", chain.ToHandlerFunc(v1Ctrl.HandleQuickLabelRender(), perm(permissions.LabelsPrint, permissions.ItemsView)...))

		// Maintenance
		r.Get("/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceGetAll(), perm(permissions.ItemsView)...))
		r.Put("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryUpdate(), perm(permissions.ItemsEdit)...))
		r.Delete("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryDelete(), perm(permissions.ItemsEdit)...))

		// Notifiers (personal, scoped to the user within the collection)
		r.Get("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleGetUserNotifiers(), perm(permissions.CollectionView)...))
		r.Post("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleCreateNotifier(), perm(permissions.CollectionView)...))
		r.Put("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateNotifier(), perm(permissions.CollectionView)...))
		r.Delete("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteNotifier(), perm(permissions.CollectionView)...))
		r.Post("/notifiers/test", chain.ToHandlerFunc(v1Ctrl.HandlerNotifierTest(), append(perm(permissions.CollectionView), a.notifierTestLimiter.middleware)...))

		// Asset-Like endpoints
		assetMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String(), authroles.RoleAttachments.String()),
		}

		r.Get("/products/search-from-barcode", chain.ToHandlerFunc(v1Ctrl.HandleProductSearchFromBarcode(a.conf.Barcode), perm(permissions.ItemsCreate)...))

		r.Get("/qrcode", chain.ToHandlerFunc(v1Ctrl.HandleGenerateQRCode(), assetMW...))
		r.Get(
			"/entities/{id}/attachments/{attachment_id}",
			chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentGet(), append(slices.Clone(assetMW), a.mwPerm(permissions.ItemsView))...),
		)

		// Labelmaker
		r.Get("/labelmaker/entity/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Get("/labelmaker/location/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetLocationLabel(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Get("/labelmaker/item/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), perm(permissions.LabelsPrint, permissions.ItemsView)...))
		r.Get("/labelmaker/asset/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetAssetLabel(), perm(permissions.LabelsPrint, permissions.ItemsView)...))

		// Reporting Services
		r.Get("/reporting/bill-of-materials", chain.ToHandlerFunc(v1Ctrl.HandleBillOfMaterialsExport(), perm(permissions.DataExport)...))

		// OpenTelemetry proxy endpoint for frontend telemetry (requires auth)
		if a.otel != nil && a.otel.IsEnabled() && a.conf.Otel.ProxyEnabled {
			r.Post("/telemetry", chain.ToHandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				a.otel.ProxyHandler().ServeHTTP(w, r)
				return nil
			}, userMW...))
		}

		r.NotFound(http.NotFound)
	})

	r.NotFound(chain.ToHandlerFunc(notFoundHandler(base)))
}

func registerMimes() {
	err := mime.AddExtensionType(".js", "application/javascript")
	if err != nil {
		panic(err)
	}

	err = mime.AddExtensionType(".mjs", "application/javascript")
	if err != nil {
		panic(err)
	}
}

// notFoundHandler perform the main logic around handling the internal SPA embed and ensuring that
// the client side routing is handled correctly.
func notFoundHandler(base string) errchain.HandlerFunc {
	tryRead := func(fs embed.FS, prefix, requestedPath string, w http.ResponseWriter) error {
		f, err := fs.Open(path.Join(prefix, requestedPath))
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()

		stat, _ := f.Stat()
		if stat.IsDir() {
			return ErrDir
		}

		contentType := mime.TypeByExtension(filepath.Ext(requestedPath))
		w.Header().Set("Content-Type", contentType)
		_, err = io.Copy(w, f)
		return err
	}

	// Pre-build the patched index.html with <base href> and config script.
	// Safety: base is validated by normalizePath (alphanumeric + /.-_ only),
	// but we HTML-escape anyway as defense in depth.
	var indexHTML []byte
	if f, err := public.Open("static/public/index.html"); err == nil {
		raw, _ := io.ReadAll(f)
		_ = f.Close()
		escaped := html.EscapeString(base)
		injection := `<base href="` + escaped + `"><script>window.__HOMEBOX_BASE__="` + escaped + `";</script>`
		content := strings.Replace(string(raw), "<head>", "<head>"+injection, 1)
		if base != "/" && !strings.Contains(content, `baseURL:"`+base+`"`) {
			// Patch Nuxt's runtime config so Vue Router knows the app's base path.
			// Without this, client-side routing breaks on page reload (router sees
			// /homebox/home but expects /home). This relies on the exact string format
			// Nuxt produces — if it changes, the warning below fires.
			content = strings.Replace(content, `baseURL:"/"`, `baseURL:"`+base+`"`, 1)
			if !strings.Contains(content, `baseURL:"`+base+`"`) {
				log.Warn().Msg("could not patch baseURL in index.html — Nuxt router may not work under subpath")
			}
		}
		indexHTML = []byte(content)
	} else {
		log.Error().Err(err).Msg("failed to open embedded index.html — SPA fallback will not work")
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		// Redirect root to app base when running under a subpath
		if base != "/" && (r.URL.Path == "/" || r.URL.Path == strings.TrimSuffix(base, "/")) {
			http.Redirect(w, r, base, http.StatusFound)
			return nil
		}

		// Reject requests outside the base path with 404
		if base != "/" && !strings.HasPrefix(r.URL.Path, base) {
			http.NotFound(w, r)
			return nil
		}

		// Strip the base prefix for file lookups
		filePath := r.URL.Path
		if base != "/" && strings.HasPrefix(filePath, base) {
			filePath = "/" + strings.TrimPrefix(filePath, base)
		}

		// Try to serve the actual file
		err := tryRead(public, "static/public", filePath, w)
		if err != nil {
			// SPA fallback: serve patched index.html
			if indexHTML == nil {
				http.Error(w, "index.html not available", http.StatusInternalServerError)
				return nil
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(indexHTML)))
			_, err = w.Write(indexHTML)
			return err
		}
		return nil
	}
}
