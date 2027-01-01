package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"
	"path"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory-backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
)

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode response: %v", err)
	}
}

// writeCoded is writeMessage with a code clients can act on.
func writeCoded(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{Error: msg, Code: code})
}

func writeMessage(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// writeError maps domain errors to HTTP status codes and hides unexpected ones.
func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, skills.ErrNotFound), errors.Is(err, skills.ErrFileNotFound):
		writeMessage(w, http.StatusNotFound, err.Error())
	case errors.Is(err, skills.ErrInvalidName), errors.Is(err, fsutil.ErrUnsafePath),
		errors.Is(err, skills.ErrMissingSkillFile), errors.Is(err, importer.ErrInvalidURL),
		errors.Is(err, importer.ErrNotFolder), errors.Is(err, importer.ErrNoSkillFile),
		errors.Is(err, importer.ErrInvalidUpload):
		writeMessage(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, importer.ErrRemoteNotFound):
		writeMessage(w, http.StatusNotFound, err.Error())
	case errors.Is(err, importer.ErrRateLimited):
		writeMessage(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, skills.ErrExists):
		writeMessage(w, http.StatusConflict, err.Error())
	case errors.Is(err, skills.ErrFileTooLarge), errors.Is(err, importer.ErrTooLarge):
		writeMessage(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		log.Printf("internal error: %v", err)
		writeMessage(w, http.StatusInternalServerError, "internal error")
	}
}

// writeRawFile serves a skill file, which anyone may have written. The type never comes from the
// extension and the headers keep a browser from running the content on this origin.
func writeRawFile(w http.ResponseWriter, filePath string, data []byte) {
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(filePath)})
	if disposition == "" {
		disposition = "attachment"
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", disposition)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Write(data)
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
