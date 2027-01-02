package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory-backend/internal/published"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
)

// These handlers serve published skills to anyone. They never look at who is asking.

const (
	defaultPageSize = 100
	maxPageSize     = 200
)

type pageResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

type publishedDetailResponse struct {
	publishedResponse
	Body     string           `json:"body"`
	Files    []fsutil.File    `json:"files"`
	Warnings []safety.Finding `json:"warnings"`
}

// pageParams reads limit and offset, answering 400 itself when they are not valid.
func pageParams(w http.ResponseWriter, query url.Values) (limit, offset int, ok bool) {
	limit = defaultPageSize
	var err error
	if raw := query.Get("limit"); raw != "" {
		if limit, err = strconv.Atoi(raw); err != nil || limit < 1 || limit > maxPageSize {
			writeMessage(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", maxPageSize))
			return 0, 0, false
		}
	}
	if raw := query.Get("offset"); raw != "" {
		if offset, err = strconv.Atoi(raw); err != nil || offset < 0 {
			writeMessage(w, http.StatusBadRequest, "offset must be 0 or more")
			return 0, 0, false
		}
	}
	return limit, offset, true
}

func (s *server) listPublished(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, offset, ok := pageParams(w, query)
	if !ok {
		return
	}
	list, total := s.Published.List(published.Filter{
		Query:         query.Get("q"),
		Author:        query.Get("author"),
		ExcludeAuthor: query.Get("excludeAuthor"),
		Category:      query.Get("category"),
		Limit:         limit,
		Offset:        offset,
	})
	items := make([]publishedResponse, 0, len(list))
	for _, sk := range list {
		items = append(items, s.toPublished(sk))
	}
	writeJSON(w, http.StatusOK, pageResponse[publishedResponse]{items, total, limit, offset})
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, offset, ok := pageParams(w, query)
	if !ok {
		return
	}
	users, total := s.Published.Users(query.Get("q"), limit, offset)
	writeJSON(w, http.StatusOK, pageResponse[published.User]{users, total, limit, offset})
}

func (s *server) getUser(w http.ResponseWriter, r *http.Request) {
	user, ok := s.Published.User(chi.URLParam(r, "userID"))
	if !ok {
		writeMessage(w, http.StatusNotFound, "user not found")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (s *server) getPublished(w http.ResponseWriter, r *http.Request) {
	sk, raw, err := s.Published.Detail(chi.URLParam(r, "userID"), chi.URLParam(r, "name"))
	if err != nil {
		writeError(w, err)
		return
	}
	_, body, err := skills.ParseSkillMD(raw)
	if err != nil {
		body = string(raw)
	}
	writeJSON(w, http.StatusOK, publishedDetailResponse{
		publishedResponse: s.toPublished(sk),
		Body:              body,
		Files:             sk.Files,
		Warnings:          sk.Warnings,
	})
}

func (s *server) getPublishedFile(w http.ResponseWriter, r *http.Request) {
	file := chi.URLParam(r, "*")
	if r.URL.RawPath != "" { // the router matched the escaped path
		decoded, err := url.PathUnescape(file)
		if err != nil {
			writeError(w, fsutil.ErrUnsafePath)
			return
		}
		file = decoded
	}
	data, err := s.Published.File(chi.URLParam(r, "userID"), chi.URLParam(r, "name"), file)
	if err != nil {
		writeError(w, err)
		return
	}
	writeRawFile(w, file, data)
}

func (s *server) publishedScript(w http.ResponseWriter, r *http.Request) {
	sk, err := s.Published.Get(chi.URLParam(r, "userID"), chi.URLParam(r, "name"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	// Only the id and the name go into the script, never the display name or description.
	w.Write([]byte(s.publicInstaller(sk.Author.ID).Script(sk.Name)))
}

func (s *server) publishedArchive(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	data, err := s.Published.Archive(chi.URLParam(r, "userID"), name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeArchive(w, name, data)
}
