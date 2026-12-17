package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	projectpkg "github.com/InnovationTeamPerformanze/mempfz/internal/project"
)

// SetActivationGate enables G5 write gating for the local HTTP API.
func (s *Server) SetActivationGate(enabled bool) {
	s.activationGate = enabled
}

// enforceActivationGate rejects local HTTP writes whose operation directory or
// explicit project is not activated on this machine.
func (s *Server) enforceActivationGate(w http.ResponseWriter, r *http.Request) bool {
	if s.store == nil || s.store.IsActivationEnforced() == false {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}

	var body []byte
	if r.Body != nil {
		limited, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		body = limited
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	explicitProject := strings.TrimSpace(r.URL.Query().Get("project"))
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	directory := strings.TrimSpace(r.URL.Query().Get("directory"))
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if len(body) > 0 {
		var payload map[string]any
		if json.Unmarshal(body, &payload) == nil {
			if v, ok := payload["project"].(string); ok && strings.TrimSpace(v) != "" {
				explicitProject = strings.TrimSpace(v)
			}
			if v, ok := payload["session_id"].(string); ok && strings.TrimSpace(v) != "" {
				sessionID = strings.TrimSpace(v)
			}
			if v, ok := payload["directory"].(string); ok && strings.TrimSpace(v) != "" {
				directory = strings.TrimSpace(v)
			}
			if v, ok := payload["cwd"].(string); ok && strings.TrimSpace(v) != "" {
				cwd = strings.TrimSpace(v)
			}
		}
	}

	if sessionID != "" {
		if sess, err := s.store.GetSession(sessionID); err == nil && sess != nil {
			if explicitProject == "" {
				explicitProject = strings.TrimSpace(sess.Project)
			}
			if directory == "" && strings.TrimSpace(sess.Directory) != "" {
				directory = strings.TrimSpace(sess.Directory)
			}
		}
	}
	if directory == "" {
		directory = cwd
	}

	if explicitProject == "" && directory == "" {
		if cwd, err := os.Getwd(); err == nil {
			directory = cwd
		}
	}

	if directory != "" && explicitProject != "" {
		res, err := mempfz.ResolveWithLookup(directory, s.store.ActivationLookup)
		if err == nil && res.State == mempfz.StateActive {
			if projectpkg.CanonicalizeProjectName(explicitProject) != res.Project {
				writeGateError(w, http.StatusConflict, "project_mismatch", "el proyecto activo en el directorio es \""+res.Project+"\"")
				return false
			}
		}
	}

	if explicitProject != "" {
		ok, err := s.store.IsProjectActivated(projectpkg.CanonicalizeProjectName(explicitProject))
		if err != nil {
			writeGateError(w, http.StatusInternalServerError, "activation_check_failed", err.Error())
			return false
		}
		if !ok {
			writeGateError(w, http.StatusConflict, "not_activated", "MemPFZ no está activo para el proyecto indicado")
			return false
		}
		return true
	}

	res, err := mempfz.ResolveWithLookup(directory, s.store.ActivationLookup)
	if err != nil {
		writeGateError(w, http.StatusInternalServerError, "activation_check_failed", err.Error())
		return false
	}
	if res.State != mempfz.StateActive {
		writeGateError(w, http.StatusConflict, "not_activated", mempfz.NotActiveMessage(directory))
		return false
	}
	return true
}

func writeGateError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}
