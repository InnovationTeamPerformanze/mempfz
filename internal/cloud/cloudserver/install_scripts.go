package cloudserver

import (
	"bytes"
	"net/http"
	"strings"
)

const installDefaultServerPlaceholder = "__MEMPFZ_DEFAULT_SERVER__"

func serveInstallScript(body []byte, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := body
		if bytes.Contains(out, []byte(installDefaultServerPlaceholder)) && strings.TrimSpace(r.Host) != "" {
			scheme := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
			if scheme == "" {
				if r.TLS != nil {
					scheme = "https"
				} else {
					scheme = "https"
				}
			}
			serverURL := scheme + "://" + strings.TrimSpace(r.Host)
			out = bytes.ReplaceAll(out, []byte(installDefaultServerPlaceholder), []byte(serverURL))
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
	}
}
