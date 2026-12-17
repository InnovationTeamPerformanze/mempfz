package cloudserver

import (
	"net/http"
	"strings"
)

// handleMe returns the authenticated principal identity. It lets installers and
// clients validate a token and learn the account's username/role with a single
// request, without exposing admin-only user listings.
func (s *CloudServer) handleMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	username := strings.TrimSpace(principal.DisplayName)
	if s.adminIdentity != nil {
		if users, err := s.adminIdentity.ListHumanUsers(r.Context()); err == nil {
			for _, user := range users {
				if user.PrincipalID == principal.ID && strings.TrimSpace(user.Username) != "" {
					username = strings.TrimSpace(user.Username)
					break
				}
			}
		}
	}
	if username == "" {
		username = strings.TrimSpace(principal.ID)
	}
	jsonResponse(w, http.StatusOK, map[string]any{
		"principal_id": principal.ID,
		"username":     username,
		"display_name": principal.DisplayName,
		"role":         string(principal.Role),
	})
}
