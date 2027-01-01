package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

type (
	workspaceKey struct{}
	sessionKey   struct{}
)

// sessionOf is who is calling, on routes behind withSession.
func sessionOf(r *http.Request) *auth.Session {
	return r.Context().Value(sessionKey{}).(*auth.Session)
}

// workspaceOf is the workspace a middleware chose for this request.
func workspaceOf(r *http.Request) *workspace.Workspace {
	return r.Context().Value(workspaceKey{}).(*workspace.Workspace)
}

func withWorkspace(r *http.Request, ws *workspace.Workspace) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), workspaceKey{}, ws))
}

// withSession checks who is calling and serves them their own workspace.
func (s *server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, status, msg := auth.Authenticate(s.Auth, r)
		if session == nil {
			writeMessage(w, status, msg)
			return
		}
		ws, err := s.Workspaces.For(session)
		if err != nil {
			writeError(w, err)
			return
		}
		s.Published.TouchProfile(session)
		r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, session))
		next.ServeHTTP(w, withWorkspace(r, ws))
	})
}

// signedLink lets an install link through only with a valid signature for this exact path.
func (s *server) signedLink(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Links.Valid(r.URL.Path, r.URL.Query().Get("t")) {
			writeCoded(w, http.StatusForbidden, "link_invalid", "this install link has expired or is not valid, copy a new one from the app")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ownerLinks serves the signed install links that name no user: they belong to the owner.
// Install scripts run from a terminal with no sign-in, so these cannot ask for a token.
func (s *server) ownerLinks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, withWorkspace(r, s.Workspaces.Owner()))
	})
}

// userLinks serves the signed install links of the user in the URL.
func (s *server) userLinks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := s.Workspaces.ByUserID(chi.URLParam(r, "userID"))
		if errors.Is(err, workspace.ErrNotFound) {
			writeMessage(w, http.StatusNotFound, "not found")
			return
		}
		if err != nil {
			writeError(w, err)
			return
		}
		next.ServeHTTP(w, withWorkspace(r, ws))
	})
}
