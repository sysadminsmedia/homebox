package main

import (
	"embed"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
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
// SecureBaseURL, which accepts only the operator's configured hostname. The
// fallback is r.Host, which caches already key on; X-Forwarded-Host never
// selects a destination for the document.
func (a *app) swaggerDocHandler(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if trusted := v1.SecureBaseURL(r, &a.conf.Options); trusted != "" {
		if u, err := url.Parse(trusted); err == nil && u.Host != "" {
			host = u.Host
		}
	}

	spec := *docs.SwaggerInfo
	spec.Host = host
	spec.BasePath = strings.TrimSuffix(a.conf.Web.AppBase, "/") + prefix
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

		r.Get("/public/contact", chain.ToHandlerFunc(v1Ctrl.HandlePublicContact(), a.mwPublicContactRateLimit))

		providers := []v1.AuthProvider{
			providers.NewLocalProvider(a.services.User),
		}

		r.Post("/users/register", chain.ToHandlerFunc(v1Ctrl.HandleUserRegistration(), a.mwRegisterRateLimit))
		r.Post("/users/login", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogin(providers...), a.mwCSRFOriginCheck(false), a.mwAuthRateLimit))
		r.Post("/users/login/passkey/begin", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyLoginBegin(), a.mwCSRFOriginCheck(false), a.mwPasskeyLoginBeginLimit))
		r.Post("/users/login/passkey/finish", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyLoginFinish(), a.mwCSRFOriginCheck(true), a.mwAuthRateLimit))
		r.Post("/users/forgot-password", chain.ToHandlerFunc(v1Ctrl.HandleForgotPassword(), a.mwAuthRateLimit))
		r.Post("/users/reset-password", chain.ToHandlerFunc(v1Ctrl.HandleResetPassword(), a.mwAuthRateLimit))
		r.Post("/users/token-exchange", chain.ToHandlerFunc(v1Ctrl.HandleTokenExchange(), a.mwAuthRateLimit))

		if a.conf.OIDC.Enabled {
			r.Get("/users/login/oidc", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLogin(), a.mwAuthRateLimit))
			r.Get("/users/login/oidc/callback", chain.ToHandlerFunc(v1Ctrl.HandleOIDCCallback(), a.mwAuthRateLimit))
		}

		userMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
		}

		// ownerMW additionally requires role=owner on the tenant collection.
		// Use it for anything that administers the collection itself rather
		// than its contents — an invited member must not be able to rename,
		// re-share, or delete a collection they were merely given access to.
		ownerMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
			a.mwGroupOwner,
		}

		// accountMW / accountOwnerMW additionally refuse tokens issued by
		// workload identity federation. Use them for anything that reads or
		// changes the account, creates or manages credentials or sessions,
		// manages notifier credentials, or manages collection membership: a
		// workload acting as a user gets its inventory, not its account. Clipped
		// so later appends never share a backing array.
		accountMW := slices.Clip(append(slices.Clone(userMW), a.mwDenyWorkloadIdentity))
		accountOwnerMW := slices.Clip(append(slices.Clone(ownerMW), a.mwDenyWorkloadIdentity))
		// sessionOnlyMW additionally rejects static API keys so only a genuine
		// interactive session can list, register, or delete passkeys.
		sessionOnlyMW := slices.Clip(append(slices.Clone(accountMW), a.mwRequireInteractiveSession))

		r.Get("/ws/events", chain.ToHandlerFunc(v1Ctrl.HandleCacheWS(), append([]errchain.Middleware{a.mwAllowQuerySessionToken}, userMW...)...))

		// User management endpoints
		r.Get("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelf(), accountMW...))
		r.Put("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfUpdate(), accountMW...))
		r.Delete("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfDelete(), accountMW...))
		r.Get("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsGet(), accountMW...))
		r.Put("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsUpdate(), accountMW...))
		r.Post("/users/logout", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogout(), accountMW...))
		r.Post("/users/logout/all", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogoutAll(), accountMW...))
		r.Get("/users/refresh", chain.ToHandlerFunc(v1Ctrl.HandleAuthRefresh(), accountMW...))
		r.Put("/users/self/change-password", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfChangePassword(), accountMW...))
		// Linking and unlinking an SSO identity both check the current password, so
		// they share the auth rate limit to slow guessing with a stolen session.
		r.Post("/users/self/oidc/link", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLinkStart(), append(accountMW, a.mwAuthRateLimit)...))
		r.Post("/users/self/oidc/unlink", chain.ToHandlerFunc(v1Ctrl.HandleOIDCUnlink(), append(accountMW, a.mwAuthRateLimit)...))

		// User API keys (static tokens that authenticate as the owning user)
		r.Get("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeysList(), accountMW...))
		r.Post("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyCreate(), accountMW...))
		r.Delete("/users/self/api-keys/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyDelete(), accountMW...))

		// User passkeys (interactive session only — API keys and workload tokens rejected)
		r.Get("/users/self/passkeys", chain.ToHandlerFunc(v1Ctrl.HandlePasskeysList(), sessionOnlyMW...))
		r.Post("/users/self/passkeys/register/begin", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyRegisterBegin(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(false), a.mwPasskeyRegBeginLimit)...))
		r.Post("/users/self/passkeys/register/finish", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyRegisterFinish(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(true), a.mwAuthRateLimit)...))
		r.Delete("/users/self/passkeys/{id}", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyDelete(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(false))...))

		// Workload identity federation: trust rules that let an external
		// workload exchange its OIDC token for a short-lived token.
		r.Get("/users/self/federated-credentials/config", chain.ToHandlerFunc(v1Ctrl.HandleWorkloadIdentityConfig(), accountMW...))
		r.Get("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialsList(), accountMW...))
		r.Post("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialCreate(), accountMW...))
		r.Delete("/users/self/federated-credentials/{id}", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialDelete(), accountMW...))

		// Group management endpoints
		r.Get("/groups/all", chain.ToHandlerFunc(v1Ctrl.HandleGroupsGetAll(), userMW...))
		r.Post("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupCreate(), accountMW...))
		r.Get("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupGet(), userMW...))
		r.Put("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupUpdate(), accountOwnerMW...))
		r.Delete("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupDelete(), accountOwnerMW...))

		r.Get("/groups/members", chain.ToHandlerFunc(v1Ctrl.HandleGroupMembersGetAll(), accountMW...))
		r.Delete("/groups/members/{user_id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupMemberRemove(), accountOwnerMW...))

		r.Get("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsGetAll(), accountMW...))
		r.Post("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsCreate(), accountOwnerMW...))
		r.Delete("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsDelete(), accountOwnerMW...))
		r.Post("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsAccept(), accountMW...))

		// Collection export/import (group-scoped)
		r.Post("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsCreate(), userMW...))
		r.Get("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsList(), userMW...))
		r.Get("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportGet(), userMW...))
		// Existing schema-v1 artifacts may predate notifier-secret omission.
		r.Get("/group/exports/{id}/download", chain.ToHandlerFunc(v1Ctrl.HandleExportDownload(), accountMW...))
		r.Delete("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportDelete(), userMW...))
		// Imports accept notifier rows from legacy archives, so they share the
		// notifier/account boundary even though current exports omit those rows.
		r.Post("/group/import", chain.ToHandlerFunc(v1Ctrl.HandleCollectionImport(), accountMW...))

		r.Get("/groups/statistics", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatistics(), userMW...))
		r.Get("/groups/statistics/search-index", chain.ToHandlerFunc(v1Ctrl.HandleSearchIndexProgress(), userMW...))
		r.Get("/groups/statistics/purchase-price", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsPriceOverTime(), userMW...))
		r.Get("/groups/statistics/locations", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsLocations(), userMW...))
		r.Get("/groups/statistics/tags", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsTags(), userMW...))

		r.Get("/coverage", chain.ToHandlerFunc(v1Ctrl.HandleCoverageReport(), userMW...))

		r.Get("/value", chain.ToHandlerFunc(v1Ctrl.HandleValueReport(), userMW...))
		r.Post("/value/history", chain.ToHandlerFunc(v1Ctrl.HandleValueHistoryImport(), userMW...))
		r.Delete("/value/history/{date}", chain.ToHandlerFunc(v1Ctrl.HandleValueHistoryDelete(), userMW...))

		// Action endpoints
		r.Post("/actions/ensure-asset-ids", chain.ToHandlerFunc(v1Ctrl.HandleEnsureAssetID(), userMW...))
		r.Post("/actions/zero-item-time-fields", chain.ToHandlerFunc(v1Ctrl.HandleItemDateZeroOut(), userMW...))
		r.Post("/actions/ensure-import-refs", chain.ToHandlerFunc(v1Ctrl.HandleEnsureImportRefs(), userMW...))
		r.Post("/actions/set-primary-photos", chain.ToHandlerFunc(v1Ctrl.HandleSetPrimaryPhotos(), userMW...))
		r.Post("/actions/create-missing-thumbnails", chain.ToHandlerFunc(v1Ctrl.HandleCreateMissingThumbnails(), userMW...))
		r.Post("/actions/wipe-inventory", chain.ToHandlerFunc(v1Ctrl.HandleWipeInventory(), userMW...))

		// Tags endpoints
		r.Get("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsGetAll(), userMW...))
		r.Post("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsCreate(), userMW...))
		r.Get("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagGet(), userMW...))
		r.Put("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagUpdate(), userMW...))
		r.Delete("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagDelete(), userMW...))

		// Entity Type endpoints
		r.Get("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeGetAll(), userMW...))
		r.Post("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeCreate(), userMW...))
		r.Put("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeUpdate(), userMW...))
		r.Delete("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeDelete(), userMW...))

		// Entity endpoints (primary)
		r.Get("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesGetAll(), userMW...))
		r.Get("/entities/search/image", chain.ToHandlerFunc(v1Ctrl.HandleImageSearchCapability(), userMW...))
		r.Post("/entities/search/image", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesGetAll(), userMW...))
		r.Post("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesCreate(), userMW...))
		r.Post("/entities/import", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesImport(), userMW...))
		r.Get("/entities/export", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesExport(), userMW...))
		r.Get("/entities/fields", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldNames(), userMW...))
		r.Get("/entities/fields/values", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldValues(), userMW...))
		r.Get("/entities/tree", chain.ToHandlerFunc(v1Ctrl.HandleLocationTreeQuery(), userMW...))

		r.Get("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityGet(), userMW...))
		r.Get("/entities/{id}/path", chain.ToHandlerFunc(v1Ctrl.HandleEntityFullPath(), userMW...))
		r.Put("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityUpdate(), userMW...))
		r.Patch("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityPatch(), userMW...))
		r.Delete("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityDelete(), userMW...))
		r.Post("/entities/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleEntityDuplicate(), userMW...))

		// Entity attachment endpoints
		r.Post("/entities/{id}/attachments", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentCreate(), userMW...))
		r.Post("/entities/{id}/attachments/external", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentExternalCreate(), userMW...))
		r.Put("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentUpdate(), userMW...))
		r.Delete("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentDelete(), userMW...))

		// Entity maintenance endpoints
		r.Get("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceLogGet(), userMW...))
		r.Post("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryCreate(), userMW...))

		r.Get("/assets/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAssetGet(), userMW...))

		// Entity Templates
		r.Get("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGetAll(), userMW...))
		r.Post("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreate(), userMW...))
		r.Get("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGet(), userMW...))
		r.Put("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesUpdate(), userMW...))
		r.Delete("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesDelete(), userMW...))
		r.Post("/templates/{id}/create-item", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreateItem(), userMW...))

		// Label Templates
		r.Get("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGetAll(), userMW...))
		r.Post("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesCreate(), userMW...))
		r.Get("/label-templates/presets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPresets(), userMW...))
		r.Get("/label-templates/barcode-formats", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesBarcodeFormats(), userMW...))
		r.Get("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGet(), userMW...))
		r.Put("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesUpdate(), userMW...))
		r.Delete("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDelete(), userMW...))
		r.Post("/label-templates/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDuplicate(), userMW...))
		r.Get("/label-templates/{id}/preview", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPreview(), userMW...))
		r.Post("/label-templates/{id}/render", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRender(), userMW...))
		r.Post("/label-templates/{id}/print", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrint(), userMW...))
		r.Post("/label-templates/{id}/render-assets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderAssets(), userMW...))
		r.Post("/label-templates/{id}/render-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderLocations(), userMW...))
		r.Post("/label-templates/{id}/print-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrintLocations(), userMW...))

		// Maintenance
		r.Get("/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceGetAll(), userMW...))
		r.Put("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryUpdate(), userMW...))
		r.Delete("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryDelete(), userMW...))

		// Notifiers
		r.Get("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleGetUserNotifiers(), accountMW...))
		r.Post("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleCreateNotifier(), accountMW...))
		r.Put("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateNotifier(), accountMW...))
		r.Delete("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteNotifier(), accountMW...))
		r.Post("/notifiers/test", chain.ToHandlerFunc(v1Ctrl.HandlerNotifierTest(), append(accountMW, a.notifierTestLimiter.middleware)...))

		// Asset-Like endpoints
		assetMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String(), authroles.RoleAttachments.String()),
		}

		r.Get("/products/search-from-barcode", chain.ToHandlerFunc(v1Ctrl.HandleProductSearchFromBarcode(a.conf.Barcode), userMW...))

		r.Get("/qrcode", chain.ToHandlerFunc(v1Ctrl.HandleGenerateQRCode(), assetMW...))
		r.Get(
			"/entities/{id}/attachments/{attachment_id}",
			chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentGet(), assetMW...),
		)

		// Labelmaker
		r.Get("/labelmaker/entity/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), userMW...))
		r.Get("/labelmaker/location/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetLocationLabel(), userMW...))
		r.Get("/labelmaker/item/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), userMW...))
		r.Get("/labelmaker/asset/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetAssetLabel(), userMW...))

		// Reporting Services
		r.Get("/reporting/bill-of-materials", chain.ToHandlerFunc(v1Ctrl.HandleBillOfMaterialsExport(), userMW...))

		// OpenTelemetry proxy endpoint for frontend telemetry (requires auth)
		if a.otel != nil && a.otel.IsEnabled() && a.conf.Otel.ProxyEnabled {
			r.Post("/telemetry", chain.ToHandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				a.otel.ProxyHandler().ServeHTTP(w, r)
				return nil
			}, userMW...))
		}

		r.NotFound(http.NotFound)
	})

	a.mountMCPRoutes(r, v1Ctrl.OIDCInitialized())

	r.NotFound(chain.ToHandlerFunc(notFoundHandler(public, base)))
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
func notFoundHandler(fsys fs.FS, base string) errchain.HandlerFunc {
	tryRead := func(fsys fs.FS, prefix, requestedPath string, w http.ResponseWriter) error {
		f, err := fsys.Open(path.Join(prefix, requestedPath))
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
	if f, err := fsys.Open("static/public/index.html"); err == nil {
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

		// Try to serve the actual file. index.html is never served raw, it
		// goes to the SPA fallback below to get the patched version.
		err := fs.ErrNotExist
		if filePath != "/index.html" {
			err = tryRead(fsys, "static/public", filePath, w)
		}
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
