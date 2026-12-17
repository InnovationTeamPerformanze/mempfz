package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

type teamTokenMeta struct {
	ID          string     `json:"id"`
	PrincipalID string     `json:"principal_id"`
	TokenPrefix string     `json:"token_prefix"`
	Name        string     `json:"name"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

type teamGrantRow struct {
	PrincipalID string `json:"principal_id"`
	Project     string `json:"project"`
}

const teamAdminUsage = `uso: mempfz admin <comando>
  user add <u> [--email e] [--role member|admin] [--display-name d]
  user list | user disable <u> | user enable <u>
  token rotate <u>
  grant <u> <proyecto> | revoke <u> <proyecto>
  project members <proyecto>`

func runTeamAdmin(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("admin", &tio)
	email := fs.String("email", "", "correo del usuario")
	role := fs.String("role", "member", "member|admin")
	display := fs.String("display-name", "", "nombre visible")
	pos, err := parseTeamFlags(fs, args)
	if err != nil || len(pos) == 0 {
		return tio.fail(teamExitUsage, "%s", teamAdminUsage)
	}
	sess, err := teamLoadSession(cfg.DataDir)
	if err != nil {
		return tio.fail(teamExitNoSession, "no hay sesión válida: ejecuta mempfz login")
	}
	api := teamAPI{base: sess.Server, token: sess.Token}
	a := teamAdmin{tio: tio, api: api, sess: sess}

	switch {
	case len(pos) == 3 && pos[0] == "user" && pos[1] == "add":
		return a.userAdd(pos[2], *email, *role, *display)
	case len(pos) == 2 && pos[0] == "user" && pos[1] == "list":
		return a.userList()
	case len(pos) == 3 && pos[0] == "user" && (pos[1] == "disable" || pos[1] == "enable"):
		return a.userSetEnabled(pos[2], pos[1] == "enable")
	case len(pos) == 3 && pos[0] == "token" && pos[1] == "rotate":
		return a.tokenRotate(pos[2])
	case len(pos) == 3 && pos[0] == "grant":
		return a.grant(pos[1], pos[2], true)
	case len(pos) == 3 && pos[0] == "revoke":
		return a.grant(pos[1], pos[2], false)
	case len(pos) == 3 && pos[0] == "project" && pos[1] == "members":
		return a.projectMembers(pos[2])
	}
	return tio.fail(teamExitUsage, "%s", teamAdminUsage)
}

type teamAdmin struct {
	tio  teamIO
	api  teamAPI
	sess teamSession
}

func (a teamAdmin) users() ([]teamHumanUser, int) {
	var users []teamHumanUser
	resp, err := a.api.getJSON("/admin/users", &users)
	if err != nil || resp.Status != http.StatusOK {
		return nil, a.tio.transportFail("listar usuarios", resp, err)
	}
	return users, teamExitOK
}

func (a teamAdmin) find(username string) (teamHumanUser, int) {
	users, code := a.users()
	if code != teamExitOK {
		return teamHumanUser{}, code
	}
	for _, u := range users {
		if u.Username == username {
			return u, teamExitOK
		}
	}
	return teamHumanUser{}, a.tio.fail(teamExitUsage, "el usuario %q no existe (mempfz admin user list)", username)
}

func (a teamAdmin) issueToken(principalID, name string) (rawToken string, meta teamTokenMeta, code int) {
	var created struct {
		RawToken string        `json:"raw_token"`
		Token    teamTokenMeta `json:"token"`
	}
	resp, err := a.api.call(http.MethodPost, "/admin/users/"+url.PathEscape(principalID)+"/tokens", map[string]string{"name": name})
	if err != nil || resp.Status != http.StatusCreated {
		return "", meta, a.tio.transportFail("emitir token", resp, err)
	}
	if err := json.Unmarshal(resp.Body, &created); err != nil || created.RawToken == "" {
		return "", meta, a.tio.fail(teamExitUnexpected, "emitir token: respuesta inválida del servidor")
	}
	return created.RawToken, created.Token, teamExitOK
}

func (a teamAdmin) userAdd(username, email, role, display string) int {
	username = strings.TrimSpace(username)
	if username == "" || (role != "member" && role != "admin") {
		return a.tio.fail(teamExitUsage, "uso: mempfz admin user add <usuario> [--email e] [--role member|admin] [--display-name d]")
	}
	body := map[string]string{"username": username, "email": email, "display_name": display, "role": role}
	var created teamHumanUser
	resp, err := a.api.call(http.MethodPost, "/admin/users", body)
	if err != nil || resp.Status != http.StatusCreated {
		return a.tio.transportFail("crear usuario", resp, err)
	}
	if err := json.Unmarshal(resp.Body, &created); err != nil || created.PrincipalID == "" {
		return a.tio.fail(teamExitUnexpected, "crear usuario: respuesta inválida del servidor")
	}
	raw, _, code := a.issueToken(created.PrincipalID, "invite")
	if code != teamExitOK {
		return code
	}
	if a.tio.json {
		a.tio.emit(map[string]any{"username": username, "role": role, "principal_id": created.PrincipalID, "token": raw, "server": a.sess.Server})
		return teamExitOK
	}
	a.tio.out("Usuario %s creado (%s). Envía este bloque por un canal privado; el token no se vuelve a mostrar:", username, role)
	a.tio.out("")
	a.tio.out("curl -fsSL %s/install.sh | sh", a.sess.Server)
	a.tio.out("echo '%s' | mempfz login --server %s --username %s --token-stdin", raw, a.sess.Server, username)
	a.tio.out("# después, dentro de cada proyecto del equipo:  mempfz init")
	return teamExitOK
}

func (a teamAdmin) userList() int {
	users, code := a.users()
	if code != teamExitOK {
		return code
	}
	sort.Slice(users, func(i, j int) bool { return users[i].Username < users[j].Username })
	if a.tio.json {
		a.tio.emit(users)
		return teamExitOK
	}
	for _, u := range users {
		state := "activo"
		if !u.Enabled {
			state = "desactivado"
		}
		a.tio.out("%-24s %-7s %-11s %s", u.Username, u.Role, state, u.Email)
	}
	return teamExitOK
}

func (a teamAdmin) userSetEnabled(username string, enable bool) int {
	u, code := a.find(username)
	if code != teamExitOK {
		return code
	}
	verb := "disable"
	if enable {
		verb = "enable"
	}
	resp, err := a.api.call(http.MethodPost, "/admin/users/"+url.PathEscape(u.PrincipalID)+"/"+verb, nil)
	if err != nil || resp.Status != http.StatusOK {
		return a.tio.transportFail("cambiar estado del usuario", resp, err)
	}
	if a.tio.json {
		a.tio.emit(map[string]any{"username": username, "enabled": enable})
		return teamExitOK
	}
	if enable {
		a.tio.out("Usuario %s activado.", username)
	} else {
		a.tio.out("Usuario %s desactivado.", username)
	}
	return teamExitOK
}

func (a teamAdmin) tokenRotate(username string) int {
	u, code := a.find(username)
	if code != teamExitOK {
		return code
	}
	raw, fresh, code := a.issueToken(u.PrincipalID, "rotated")
	if code != teamExitOK {
		return code
	}
	if !a.tio.json {
		a.tio.out("Token nuevo para %s (se muestra una sola vez): %s", username, raw)
	}
	var tokens []teamTokenMeta
	resp, err := a.api.getJSON("/admin/users/"+url.PathEscape(u.PrincipalID)+"/tokens", &tokens)
	if err != nil || resp.Status != http.StatusOK {
		return a.tio.transportFail("listar tokens", resp, err)
	}
	revoked := 0
	for _, t := range tokens {
		if t.RevokedAt != nil || t.ID == fresh.ID {
			continue
		}
		r, err := a.api.call(http.MethodPost, "/admin/tokens/"+url.PathEscape(t.ID)+"/revoke", map[string]string{"reason": "rotated"})
		if err != nil || r.Status != http.StatusOK {
			return a.tio.transportFail(fmt.Sprintf("revocar token %s", t.TokenPrefix), r, err)
		}
		revoked++
	}
	if a.tio.json {
		a.tio.emit(map[string]any{"username": username, "token": raw, "revoked": revoked})
		return teamExitOK
	}
	a.tio.out("Se revocaron %d tokens anteriores.", revoked)
	return teamExitOK
}

func (a teamAdmin) grant(username, project string, create bool) int {
	u, code := a.find(username)
	if code != teamExitOK {
		return code
	}
	var resp teamResp
	var err error
	if create {
		resp, err = teamGrant(a.api, u.PrincipalID, project)
		if err == nil && resp.Status >= 300 {
			return a.tio.transportFail("dar acceso", resp, nil)
		}
	} else {
		resp, err = a.api.call(http.MethodPost, "/admin/users/"+url.PathEscape(u.PrincipalID)+"/grants/"+url.PathEscape(project)+"/revoke", nil)
		if err == nil && resp.Status != http.StatusOK {
			return a.tio.transportFail("quitar acceso", resp, nil)
		}
	}
	if err != nil {
		return a.tio.transportFail("gestionar acceso", resp, err)
	}
	if a.tio.json {
		a.tio.emit(map[string]any{"username": username, "project": project, "granted": create})
		return teamExitOK
	}
	if create {
		a.tio.out("%s tiene acceso a %s.", username, project)
	} else {
		a.tio.out("%s ya no tiene acceso a %s.", username, project)
	}
	return teamExitOK
}

func (a teamAdmin) projectMembers(project string) int {
	users, code := a.users()
	if code != teamExitOK {
		return code
	}
	var members []string
	for _, u := range users {
		var grants []teamGrantRow
		resp, err := a.api.getJSON("/admin/users/"+url.PathEscape(u.PrincipalID)+"/grants", &grants)
		if err != nil || resp.Status != http.StatusOK {
			return a.tio.transportFail("listar accesos de "+u.Username, resp, err)
		}
		for _, g := range grants {
			if g.Project == project {
				members = append(members, u.Username)
				break
			}
		}
	}
	sort.Strings(members)
	if a.tio.json {
		a.tio.emit(map[string]any{"project": project, "members": members})
		return teamExitOK
	}
	if len(members) == 0 {
		a.tio.out("El proyecto %s no tiene miembros.", project)
		return teamExitOK
	}
	a.tio.out("Miembros de %s:", project)
	for _, m := range members {
		a.tio.out("  %s", m)
	}
	return teamExitOK
}
