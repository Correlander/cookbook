package main

import (
	"context"
	"database/sql"
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

//go:embed web/dist
var frontendFiles embed.FS

func handlerWithAuth(db *sql.DB, auth authHandler) http.Handler {
	cfg, _ := loadConfig()
	return handlerWithAuthConfig(db, auth, cfg)
}

// routeAccess says who may reach a route. Every route names one, and the handler
// behind it still decides what that person may see or change.
type routeAccess int

const (
	// anyone needs no account. Changes must still come from this site's pages.
	anyone routeAccess = iota + 1
	// signedIn needs a session. Changes are written to the audit log.
	signedIn
	// recentlySignedIn is signedIn within the last ten minutes, for actions that
	// a borrowed or stolen session must not be able to do.
	recentlySignedIn
	// signedByPeer is for other Cookbook servers. The handler checks the signature.
	signedByPeer
)

type route struct {
	pattern string
	access  routeAccess
	handler http.HandlerFunc
}

func handlerWithAuthConfig(db *sql.DB, auth authHandler, cfg config) http.Handler {
	auth.trustedProxies = cfg.trustedProxies
	mux := newAPIMux(apiRoutes(db, auth, cfg), func(needed routeAccess, handler http.Handler) http.Handler {
		return requireAccess(db, auth.origin, needed, handler)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/", staticFrontendHandler)
	return securityHeaders(apiPathCanonicalityGuard(mux))
}

func requireAccess(db *sql.DB, origin string, needed routeAccess, handler http.Handler) http.Handler {
	switch needed {
	case signedByPeer:
		return handler
	case anyone:
		return csrfProtection(origin, handler)
	case recentlySignedIn:
		handler = requireRecentAuthentication(db, handler)
	case signedIn:
	}
	return csrfProtection(origin, requireSession(db, auditChanges(db, handler)))
}

func newAPIMux(routes []route, protect func(routeAccess, http.Handler) http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.Handle(route.pattern, protect(route.access, route.handler))
	}
	mux.Handle("/api/", protect(signedIn, unknownAPIRoute(mux)))
	return mux
}

// unknownAPIRoute answers for addresses and methods that aren't in the list.
func unknownAPIRoute(mux *http.ServeMux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			other := r.Clone(r.Context())
			other.Method = method
			if _, pattern := mux.Handler(other); pattern != "/api/" {
				writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
				return
			}
		}
		writeError(w, http.StatusNotFound, "not_found")
	}
}

// apiRoutes is the only list of API addresses and who may use each one.
func apiRoutes(db *sql.DB, auth authHandler, cfg config) []route {
	api := apiHandler{db: db, mediaDir: cfg.mediaDir, federationKeyDir: cfg.federationKeyDir, followClient: cfg.followClient}
	passkeys := passkeyHandler{db: db, webauthn: auth.webauthn, secureCookies: auth.secureCookies, trustedProxies: cfg.trustedProxies}
	sessions := sessionHandler{db: db, secureCookies: auth.secureCookies}
	media := mediaHandler{db: db, rootDir: cfg.mediaDir}
	peers := federationInboxHandler{db: db, origin: cfg.federationOrigin, trustedProxies: cfg.trustedProxies}
	courses := func(next http.HandlerFunc) http.HandlerFunc { return whenCoursesEnabled(db, next) }

	return []route{
		// Signing in
		{"POST /api/auth/email", anyone, auth.requestEmail},
		{"POST /api/auth/consume", anyone, auth.consumeEmail},
		{"GET /api/auth/me", anyone, auth.me},
		{"POST /api/auth/logout", anyone, auth.logout},
		{"POST /api/auth/passkey/login/begin", anyone, passkeys.beginLogin},
		{"POST /api/auth/passkey/login/finish", anyone, passkeys.finishLogin},
		{"POST /api/auth/passkey/enrollment/begin", anyone, passkeys.enrollmentBegin},
		{"POST /api/auth/passkey/enrollment/finish", anyone, passkeys.enrollmentFinish},
		{"POST /api/auth/passkey/register/begin", recentlySignedIn, passkeys.beginRegistration},
		{"POST /api/auth/passkey/register/finish", recentlySignedIn, passkeys.finishRegistration},
		{"GET /api/auth/passkeys", signedIn, passkeys.list},
		{"DELETE /api/auth/passkeys/{id}", recentlySignedIn, passkeys.remove},
		{"GET /api/auth/sessions", signedIn, sessions.list},
		{"DELETE /api/auth/sessions/{id}", signedIn, sessions.revoke},

		// Public pages
		{"GET /api/public/config", anyone, publicConfigFor(db, auth).ServeHTTP},
		{"GET /api/public/recipes", anyone, publicRecipeHandler{db: db}.ServeHTTP},
		{"GET /api/public/recipes/{id}", anyone, publicRecipeDetailHandler{db: db}.ServeHTTP},
		{"GET /api/public/remote-recipes", anyone, publicFederationRecipesHandler{db: db}.ServeHTTP},
		{"GET /api/public/cookbooks", anyone, publicCookbooksHandler{db: db}.ServeHTTP},
		{"GET /api/public/cookbooks/{id}", anyone, publicCookbookByIDHandler{db: db}.ServeHTTP},
		{"GET /api/public/cookbooks/{id}/feed", anyone, cookbookFeedHandler{db: db}.ServeHTTP},
		{"GET /api/public/cookbooks/{id}/recipes", anyone, publicCookbookRecipesHandler{db: db}.ServeHTTP},
		{"GET /api/public/courses", anyone, courses(api.publicCourses)},
		{"GET /api/public/courses/{id}", anyone, courses(api.courseItem)},
		{"GET /api/public/courses/{id}/lessons", anyone, courses(api.courseLessons)},

		// Recipes
		{"GET /api/recipes", signedIn, api.recipes},
		{"POST /api/recipes", signedIn, api.recipes},
		{"GET /api/recipes/trash", signedIn, api.recipeTrash},
		{"GET /api/recipes/{id}", signedIn, api.recipeByID},
		{"PUT /api/recipes/{id}", signedIn, api.recipeByID},
		{"DELETE /api/recipes/{id}", signedIn, api.recipeByID},
		{"POST /api/recipes/{id}/restore", signedIn, api.restoreTrashedRecipe},
		{"GET /api/recipes/{id}/publication", signedIn, api.recipePublication},
		{"PUT /api/recipes/{id}/publication", signedIn, api.recipePublication},
		{"POST /api/recipes/{id}/fork", signedIn, api.forkRecipe},
		{"POST /api/recipes/{id}/transfer", recentlySignedIn, api.transferRecipe},
		{"POST /api/recipes/{id}/federation-retention", recentlySignedIn, api.federationRetentionAssertion},
		{"GET /api/recipes/{id}/revisions", signedIn, api.recipeRevisions},
		{"GET /api/recipes/{id}/revisions/diff", signedIn, api.recipeRevisionDiff},
		{"POST /api/recipes/{id}/revisions/{version}/restore", signedIn, api.restoreRecipeRevision},
		{"GET /api/recipes/{id}/image", anyone, withSessionIfAny(db, media.ServeHTTP)},
		{"POST /api/recipes/{id}/image", signedIn, media.ServeHTTP},
		{"PUT /api/recipes/{id}/image", signedIn, media.ServeHTTP},
		{"DELETE /api/recipes/{id}/image", signedIn, media.ServeHTTP},

		// Cookbooks
		{"GET /api/cookbooks", signedIn, api.cookbooks},
		{"POST /api/cookbooks", signedIn, api.cookbooks},
		{"GET /api/cookbooks/{id}", signedIn, api.cookbookByID},
		{"PATCH /api/cookbooks/{id}", signedIn, api.cookbookByID},
		{"DELETE /api/cookbooks/{id}/recipes/{recipe_id}", signedIn, api.cookbookRecipe},
		{"GET /api/cookbooks/{id}/members", signedIn, api.cookbookMembers},
		{"PATCH /api/cookbooks/{id}/members", signedIn, api.cookbookMembers},
		{"DELETE /api/cookbooks/{id}/members", signedIn, api.cookbookMembers},
		{"GET /api/cookbooks/{id}/members/invitations", signedIn, api.cookbookInvitations},
		{"POST /api/cookbooks/{id}/members/invitations", signedIn, api.cookbookInvitations},
		{"DELETE /api/cookbooks/{id}/members/invitations", signedIn, api.cookbookInvitations},

		// Cookbooks followed on other sites
		{"GET /api/following", signedIn, api.followedCookbooks},
		{"POST /api/following", signedIn, api.followCookbook},
		{"GET /api/following/{id}", signedIn, api.followedCookbook},
		{"DELETE /api/following/{id}", signedIn, api.unfollowCookbook},
		{"POST /api/following/{id}/check", signedIn, api.checkFollowedCookbookNow},
		{"GET /api/following/{id}/recipes/{recipe_id}", signedIn, api.followedRecipe},
		{"GET /api/following/{id}/recipes/{recipe_id}/image", signedIn, api.followedRecipeImage},
		{"POST /api/following/{id}/recipes/{recipe_id}/copy", signedIn, api.copyFollowedRecipe},

		// Menus
		{"GET /api/menus", signedIn, api.mealMenus},
		{"POST /api/menus", signedIn, api.mealMenus},
		{"GET /api/menus/{id}", signedIn, api.mealMenu},
		{"PUT /api/menus/{id}", signedIn, api.mealMenu},
		{"DELETE /api/menus/{id}", signedIn, api.mealMenu},
		{"POST /api/menus/{id}/entries", signedIn, api.addMealMenuEntry},
		{"PUT /api/menus/{id}/entries/order", signedIn, api.reorderMealMenu},
		{"PUT /api/menus/{id}/entries/{entry_id}", signedIn, api.mealMenuEntry},
		{"DELETE /api/menus/{id}/entries/{entry_id}", signedIn, api.mealMenuEntry},

		// Courses
		{"GET /api/courses", signedIn, courses(api.courseCollection)},
		{"POST /api/courses", signedIn, courses(api.courseCollection)},
		{"GET /api/courses/{id}", signedIn, courses(api.courseItem)},
		{"PATCH /api/courses/{id}", signedIn, courses(api.courseItem)},
		{"DELETE /api/courses/{id}", signedIn, courses(api.courseItem)},
		{"GET /api/courses/{id}/lessons", signedIn, courses(api.courseLessons)},
		{"POST /api/courses/{id}/lessons", signedIn, courses(api.courseLessons)},
		{"PATCH /api/courses/{id}/lessons/{lesson_id}", signedIn, courses(api.courseLessonItem)},
		{"DELETE /api/courses/{id}/lessons/{lesson_id}", signedIn, courses(api.courseLessonItem)},

		// The Library: what someone owns, shares or saved
		{"GET /api/library/recipes", signedIn, api.libraryRecipes},
		{"GET /api/library/recipes/remote", signedIn, api.libraryRemoteRecipeDetailGuard},
		{"GET /api/library/cookbooks", signedIn, api.libraryCookbooks},
		{"GET /api/library/courses", signedIn, api.libraryCourses},
		{"GET /api/library/menus", signedIn, api.mealMenus},
		{"GET /api/library/bookmarks", signedIn, api.recipeBookmarks},
		{"POST /api/library/bookmarks", signedIn, api.recipeBookmarks},
		{"GET /api/library/bookmarks/status", signedIn, api.recipeBookmarkStatus},
		{"DELETE /api/library/bookmarks/{id}", signedIn, api.recipeBookmarks},
		{"GET /api/library/bookmarks/{id}/snapshot", signedIn, api.remoteSnapshotByBookmark},
		{"POST /api/library/bookmarks/{id}/capture", signedIn, api.captureRemoteSnapshotHTTP},
		{"GET /api/library/cookbook-bookmarks", signedIn, api.cookbookBookmarks},
		{"POST /api/library/cookbook-bookmarks", signedIn, api.cookbookBookmarks},
		{"GET /api/library/cookbook-bookmarks/status", signedIn, api.cookbookBookmarkStatus},
		{"DELETE /api/library/cookbook-bookmarks/{id}", signedIn, api.cookbookBookmarks},
		{"GET /api/library/course-bookmarks", signedIn, api.courseBookmarks},
		{"POST /api/library/course-bookmarks", signedIn, api.courseBookmarks},
		{"GET /api/library/course-bookmarks/status", signedIn, api.courseBookmarkStatus},
		{"DELETE /api/library/course-bookmarks/{id}", signedIn, api.courseBookmarks},

		// The account
		{"GET /api/account/creator-profile", signedIn, api.creatorProfileSelf},
		{"PUT /api/account/creator-profile", signedIn, api.creatorProfileSelf},
		{"PUT /api/account/display-name", signedIn, api.accountDisplayName},
		{"GET /api/creator-profiles/{id}", signedIn, api.creatorProfileByID},
		{"GET /api/creator-profiles/{id}/recipes", signedIn, api.creatorProfileRecipes},
		{"GET /api/creator-profiles/{id}/cookbooks", signedIn, api.creatorProfileCookbooks},
		{"GET /api/creator-profiles/{id}/courses", signedIn, api.creatorProfileCourses},
		{"GET /api/export", signedIn, api.exportData},
		{"POST /api/import", signedIn, api.importData},

		// Running the site
		{"GET /api/admin/settings", signedIn, api.instanceSettings},
		{"PATCH /api/admin/settings", recentlySignedIn, api.instanceSettings},
		{"GET /api/admin/users", signedIn, api.adminUsers},
		{"PATCH /api/admin/users/{id}", recentlySignedIn, api.adminUserByID},
		{"GET /api/admin/audit", signedIn, api.auditEvents},
		{"GET /api/admin/invitations", signedIn, api.invitations},
		{"POST /api/admin/invitations", signedIn, api.invitations},
		{"DELETE /api/admin/invitations", signedIn, api.invitations},
		{"PATCH /api/admin/library/snapshots/{id}", recentlySignedIn, api.moderateRemoteSnapshot},
		{"GET /api/instance/authority", signedIn, api.instanceAuthority},
		{"GET /api/instance/owner-transfers", signedIn, ownerTransferReadHandler{db: db}.ServeHTTP},
		{"POST /api/instance/owner-transfers", recentlySignedIn, api.createOwnerTransfer},
		{"POST /api/instance/owner-transfers/{id}/accept", recentlySignedIn, api.acceptOwnerTransfer},
		{"DELETE /api/instance/owner-transfers/{id}", recentlySignedIn, api.cancelOwnerTransfer},

		// Federation
		{"POST /api/federation/inbox", signedByPeer, peers.ServeHTTP},
		{"GET /api/admin/federation/peers", signedIn, api.federationPeers},
		{"POST /api/admin/federation/peers", recentlySignedIn, api.federationPeers},
		{"PATCH /api/admin/federation/peers", recentlySignedIn, api.federationPeers},
		{"DELETE /api/admin/federation/peers", recentlySignedIn, api.federationPeers},
		{"POST /api/admin/federation/keys", recentlySignedIn, api.federationPeerKeys},
		{"DELETE /api/admin/federation/keys", recentlySignedIn, api.federationPeerKeys},
		{"GET /api/admin/federation/resources", signedIn, api.federationResources},
		{"PATCH /api/admin/federation/resources", recentlySignedIn, api.federationResources},
		{"GET /api/admin/federation/identity", signedIn, api.federationIdentity},
		{"POST /api/admin/federation/identity/rotation", recentlySignedIn, api.federationIdentityRotation},
		{"GET /api/admin/federation/outbox", signedIn, api.federationOutbox},
		{"POST /api/admin/federation/outbox", recentlySignedIn, api.federationOutbox},
		{"DELETE /api/admin/federation/outbox", recentlySignedIn, api.federationOutbox},
	}
}

// withSessionIfAny tells the handler who is asking when they are signed in, and
// lets everybody else through as a visitor.
func withSessionIfAny(db *sql.DB, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := sessionUser(db, r); ok {
			r = r.WithContext(context.WithValue(r.Context(), userContextKey{}, uid))
		}
		next(w, r)
	}
}

// apiPathCanonicalityGuard refuses alternative spellings of an API address, so
// each one reaches exactly the route it is listed as.
func apiPathCanonicalityGuard(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		apiPath := strings.TrimLeft(path, "/")
		if apiPath != "api" && !strings.HasPrefix(apiPath, "api/") {
			mux.ServeHTTP(w, r)
			return
		}

		escapedPath := strings.ToLower(r.URL.EscapedPath())
		ambiguous := strings.Contains(escapedPath, "%2f") || strings.Contains(path, "//") || strings.HasSuffix(path, "/")
		if !ambiguous {
			for _, segment := range strings.Split(path, "/") {
				if segment == "." || segment == ".." {
					ambiguous = true
					break
				}
			}
		}
		if ambiguous {
			w.Header().Set("Cache-Control", "no-store")
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func staticFrontendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	static, err := fs.Sub(frontendFiles, "web/dist")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "static_unavailable"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	file, err := static.Open(path)
	if err != nil || strings.HasSuffix(r.URL.Path, "/") {
		if file != nil {
			_ = file.Close()
		}
		path = "index.html"
		file, err = static.Open(path)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	reader, readable := file.(io.ReadSeeker)
	if err != nil || !readable {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(filepath.Ext(path))
	if contentType == "" {
		switch filepath.Ext(path) {
		case ".css":
			contentType = "text/css; charset=utf-8"
		case ".html":
			contentType = "text/html; charset=utf-8"
		case ".js":
			contentType = "text/javascript; charset=utf-8"
		}
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), reader)
}
