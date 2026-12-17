package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloud/autosync"
	"github.com/InnovationTeamPerformanze/mempfz/internal/cloud/remote"
	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

type teamHumanUser struct {
	PrincipalID string `json:"principal_id"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Enabled     bool   `json:"enabled"`
}

func teamProjectRoot() (string, error) {
	cwd, err := teamGetwd()
	if err != nil {
		return "", err
	}
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = cwd
	if out, err := cmd.Output(); err == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			cwd = top
		}
	}
	return mempfz.CanonicalPath(cwd)
}

func teamSplitMembers(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func teamGrant(api teamAPI, principalID, project string) (teamResp, error) {
	resp, err := api.call(http.MethodPost, "/admin/users/"+url.PathEscape(principalID)+"/grants", map[string]string{"project": project})
	if err != nil {
		return resp, err
	}
	if resp.Status == http.StatusConflict ||
		(resp.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(string(resp.Body)), "already")) {
		resp.Status = http.StatusOK
	}
	return resp, nil
}

func runTeamInit(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("init", &tio)
	projectFlag := fs.String("project", "", "nombre del proyecto")
	membersFlag := fs.String("members", "", "usuarios separados por comas")
	allMembers := fs.Bool("all-members", false, "dar acceso a todos los usuarios")
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz init [--project <nombre>] [--members u1,u2 | --all-members]")
	}

	root, err := teamProjectRoot()
	if err != nil {
		return tio.fail(teamExitUnexpected, "resolver la raíz del proyecto: %v", err)
	}
	sess, err := teamLoadSession(cfg.DataDir)
	if err != nil {
		return tio.fail(teamExitNoSession, "no hay sesión válida: ejecuta mempfz login")
	}
	api := teamAPI{base: sess.Server, token: sess.Token}

	var project string
	isNew := false
	configPath := mempfz.ConfigPath(root)
	data, readErr := os.ReadFile(configPath)
	switch {
	case readErr == nil:
		pc, err := mempfz.ParseConfig(data)
		if err != nil {
			return tio.fail(teamExitConflict, "configuración inválida en %s: %v", mempfz.ConfigRel, err)
		}
		if strings.TrimRight(pc.Server, "/") != strings.TrimRight(sess.Server, "/") {
			return tio.fail(teamExitConflict, "el proyecto usa el servidor %s pero tu sesión es de %s (ejecuta mempfz login con el servidor correcto)", pc.Server, sess.Server)
		}
		project = pc.Project
		probe, err := api.call(http.MethodGet, "/sync/pull?project="+url.QueryEscape(project), nil)
		if err != nil {
			return tio.transportFail("comprobar acceso", probe, err)
		}
		switch {
		case probe.Status == http.StatusUnauthorized:
			return tio.fail(teamExitNoSession, "sesión no válida (401): ejecuta mempfz login")
		case probe.Status == http.StatusForbidden:
			return tio.fail(teamExitForbidden, "no tienes acceso al proyecto %q: pide acceso al admin", project)
		case probe.Status != http.StatusOK:
			return tio.transportFail("comprobar acceso", probe, nil)
		}
	case os.IsNotExist(readErr):
		isNew = true
		if sess.Role != "admin" {
			return tio.fail(teamExitForbidden, "este proyecto aún no usa MemPFZ: pide a un admin que lo inicie")
		}
		project = strings.TrimSpace(*projectFlag)
		if project == "" {
			project = mempfz.DefaultProjectFromDir(root)
		}
		candidate := &mempfz.Config{Version: 1, Server: sess.Server, Project: project, Language: "es"}
		if err := mempfz.ValidateConfig(candidate); err != nil {
			return tio.fail(teamExitUsage, "proyecto inválido: %v", err)
		}
		members := teamSplitMembers(*membersFlag)
		if !*allMembers && len(members) == 0 {
			return tio.fail(teamExitUsage, "indica quién participa: --members u1,u2 o --all-members")
		}
		if code := teamGrantProject(tio, api, sess, project, members, *allMembers); code != teamExitOK {
			return code
		}
		now := mempfz.NowRFC3339()
		candidate.CreatedBy = sess.Username
		candidate.CreatedAt = now
		if err := mempfz.WriteConfig(root, candidate); err != nil {
			return tio.fail(teamExitUnexpected, "escribir %s: %v", mempfz.ConfigRel, err)
		}
		if err := mempfz.WriteReadme(root, candidate); err != nil {
			return tio.fail(teamExitUnexpected, "escribir README: %v", err)
		}
	default:
		return tio.fail(teamExitUnexpected, "leer %s: %v", mempfz.ConfigRel, readErr)
	}

	s, err := teamOpenStore(cfg)
	if err != nil {
		return tio.fail(teamExitUnexpected, "abrir la base local: %v", err)
	}
	defer s.Close()
	if err := s.RegisterActivation(root, project, sess.Username); err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	if err := s.EnrollProject(project); err != nil {
		return tio.fail(teamExitUnexpected, "activar sincronización: %v", err)
	}
	if err := s.RefreshActivationCache(); err != nil {
		return tio.fail(teamExitUnexpected, "actualizar caché de activaciones: %v", err)
	}

	res, code := teamInitialDownload(tio, s, api, project)
	if code != teamExitOK {
		return code
	}

	if tio.json {
		tio.emit(map[string]any{"downloaded": res.observations, "people": res.people, "project": project, "active": true, "new": isNew})
		return teamExitOK
	}
	tio.out("%d memorias descargadas de %d personas. Proyecto activo.", res.observations, res.people)
	if isNew {
		tio.out("Commitea la carpeta .mempfz/")
	}
	return teamExitOK
}

func teamGrantProject(tio teamIO, api teamAPI, sess teamSession, project string, members []string, all bool) int {
	var users []teamHumanUser
	resp, err := api.getJSON("/admin/users", &users)
	if err != nil || resp.Status != http.StatusOK {
		return tio.transportFail("listar usuarios", resp, err)
	}
	byName := map[string]teamHumanUser{}
	for _, u := range users {
		byName[u.Username] = u
	}
	targets := []string{sess.Username}
	if all {
		for _, u := range users {
			if u.Enabled {
				targets = append(targets, u.Username)
			}
		}
	} else {
		targets = append(targets, members...)
	}
	granted := map[string]bool{}
	for _, name := range targets {
		if granted[name] {
			continue
		}
		granted[name] = true
		u, ok := byName[name]
		if !ok {
			return tio.fail(teamExitUsage, "el usuario %q no existe (mempfz admin user list)", name)
		}
		gr, err := teamGrant(api, u.PrincipalID, project)
		if err != nil || gr.Status >= 300 {
			return tio.transportFail("dar acceso a "+name, gr, err)
		}
	}
	return teamExitOK
}

type teamDownloadResult struct {
	observations int
	people       int
	applied      int
}

func teamLeaseOwner(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, os.Getpid(), time.Now().UnixNano())
}

// teamAcquireLease is best-effort: the running daemon renews its own lease
// every cycle, so waiting for it would never succeed. Every apply is
// idempotent by sync_id, so overlapping with a daemon cycle only re-applies.
func teamAcquireLease(s *store.Store, target, owner string) bool {
	deadline := time.Now().Add(3 * time.Second)
	for {
		if ok, err := s.AcquireSyncLease(target, owner, 60*time.Second, time.Now().UTC()); err == nil && ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func teamPullPage(api teamAPI, since int64, limit int) (*remote.PullMutationsResponse, teamResp, error) {
	var page remote.PullMutationsResponse
	resp, err := api.getJSON(fmt.Sprintf("/sync/mutations/pull?since_seq=%d&limit=%d", since, limit), &page)
	if err != nil || resp.Status != http.StatusOK {
		return nil, resp, err
	}
	return &page, resp, nil
}

func teamToStoreMutation(target string, m remote.PulledMutation) store.SyncMutation {
	return store.SyncMutation{
		Seq: m.Seq, TargetKey: target, Project: m.Project, Entity: m.Entity, EntityKey: m.EntityKey,
		Op: m.Op, Payload: string(m.Payload), Source: store.SyncSourceRemote, OccurredAt: m.OccurredAt,
	}
}

func teamSetCursor(s *store.Store, target string, seq int64) error {
	_, err := s.DB().Exec(`UPDATE sync_state SET last_pulled_seq = ?, updated_at = datetime('now') WHERE target_key = ?`, seq, target)
	return err
}

// teamInitialDownload replays the full server history of one project. The
// store skips every mutation at or below the pull cursor, so the cursor is
// rewound to zero while the sync lease keeps the daemon out, and restored (or
// advanced when no other project is active) afterwards. Re-running is safe:
// every mutation is identified by its sync_id.
func teamInitialDownload(tio teamIO, s *store.Store, api teamAPI, project string) (teamDownloadResult, int) {
	var res teamDownloadResult
	target := autosync.DefaultConfig().TargetKey
	owner := teamLeaseOwner("team-init")
	if !teamAcquireLease(s, target, owner) {
		tio.debug("el daemon mantiene el lease; se continúa sin él")
	}
	defer func() { _ = s.ReleaseSyncLease(target, owner) }()

	cursor, err := s.InitialProjectCursor(project)
	if err != nil {
		return res, tio.fail(teamExitUnexpected, "leer cursor inicial: %v", err)
	}

	authors := map[string]bool{}
	var since, latest int64
	for {
		page, resp, err := teamPullPage(api, since, 100)
		if page == nil {
			return res, tio.transportFail("descargar historial", resp, err)
		}
		if page.LatestSeq > latest {
			latest = page.LatestSeq
		}
		for _, m := range page.Mutations {
			if m.Seq > since {
				since = m.Seq
			}
			if normalized, _ := store.NormalizeProject(m.Project); normalized != project {
				continue
			}
			if m.Seq <= cursor {
				continue
			}
			if err := s.ApplyInitialProjectPulledMutation(target, teamToStoreMutation(target, m)); err != nil {
				return res, tio.fail(teamExitUnexpected, "aplicar mutación %d: %v", m.Seq, err)
			}
			if err := s.SetInitialProjectCursor(project, m.Seq); err != nil {
				return res, tio.fail(teamExitUnexpected, "guardar progreso de descarga: %v", err)
			}
			cursor = m.Seq
			res.applied++
			if m.Entity == store.SyncEntityObservation && m.Op == store.SyncOpUpsert {
				res.observations++
				if who := teamPayloadAuthor(m.Payload); who != "" {
					authors[who] = true
				}
			}
		}
		total := latest
		if total < since {
			total = since
		}
		if !tio.json && total > 0 {
			tio.info("Descargando… %s/%s (%d %%)", teamThousands(since), teamThousands(total), since*100/total)
		}
		if !page.HasMore || len(page.Mutations) == 0 {
			break
		}
	}
	res.people = len(authors)
	if res.people == 0 {
		res.people = 1
	}
	return res, teamExitOK
}

func teamPayloadAuthor(payload []byte) string {
	var p struct {
		CreatedBy string `json:"created_by"`
		Author    string `json:"author"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return ""
	}
	if p.CreatedBy != "" {
		return p.CreatedBy
	}
	return p.Author
}

func teamThousands(n int64) string {
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ─── leave ───────────────────────────────────────────────────────────────────

func runTeamLeave(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("leave", &tio)
	purge := fs.Bool("purge", false, "borra la memoria local del proyecto")
	yes := fs.Bool("yes", false, "no pedir confirmación")
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz leave [--purge] [--yes]")
	}
	s, err := teamOpenStore(cfg)
	if err != nil {
		return tio.fail(teamExitUnexpected, "abrir la base local: %v", err)
	}
	defer s.Close()
	cwd, err := teamGetwd()
	if err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	res, err := mempfz.ResolveWithLookup(cwd, s.ActivationLookup)
	if err != nil {
		return tio.fail(teamExitConflict, "configuración inválida: %v", err)
	}
	if res.State != mempfz.StateActive {
		return tio.fail(teamExitNotProject, "%s", mempfz.NotActiveMessage(res.Dir))
	}
	if *purge && !*yes {
		if tio.json {
			return tio.fail(teamExitUsage, "--purge con --json requiere --yes")
		}
		fmt.Fprintf(teamStderr, "Esto borra la memoria local del proyecto %q (la nube no se toca). ¿Continuar? [y/N] ", res.Project)
		line, _ := bufio.NewReader(teamStdin).ReadString('\n')
		if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" && answer != "s" && answer != "si" && answer != "sí" {
			tio.out("Cancelado: no se hizo ningún cambio.")
			return teamExitUsage
		}
	}
	if _, _, err := s.UnregisterActivation(res.Root); err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	stillActive, err := s.IsProjectActivated(res.Project)
	if err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	if !stillActive {
		if err := s.UnenrollProject(res.Project); err != nil {
			return tio.fail(teamExitUnexpected, "%v", err)
		}
	}
	if err := s.RefreshActivationCache(); err != nil {
		return tio.fail(teamExitUnexpected, "actualizar caché de activaciones: %v", err)
	}
	purged := map[string]int64{}
	if *purge {
		if stillActive {
			tio.info("aviso: otra carpeta mantiene activo %q; no se borra su memoria local", res.Project)
		} else if purged, err = teamPurgeProject(s.DB(), res.Project); err != nil {
			return tio.fail(teamExitUnexpected, "borrar la memoria local: %v", err)
		}
	}
	if tio.json {
		tio.emit(map[string]any{"project": res.Project, "root": res.Root, "active": false, "purged": purged})
		return teamExitOK
	}
	if *purge && !stillActive {
		tio.out("Proyecto %q desactivado y memoria local borrada (%d observaciones, %d prompts, %d sesiones). La nube no se tocó.", res.Project, purged["observations"], purged["prompts"], purged["sessions"])
	} else {
		tio.out("Proyecto %q desactivado. La memoria local se conserva.", res.Project)
	}
	return teamExitOK
}

// teamPurgeProject deletes the local rows of one project in one transaction.
// It never enqueues sync mutations, so nothing reaches the cloud.
func teamPurgeProject(db *sql.DB, project string) (map[string]int64, error) {
	counts := map[string]int64{}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	steps := []struct {
		key, query string
	}{
		{"relations", `DELETE FROM memory_relations WHERE source_id IN (SELECT sync_id FROM observations WHERE project = ?1) OR target_id IN (SELECT sync_id FROM observations WHERE project = ?1)`},
		{"observations", `DELETE FROM observations WHERE project = ?1`},
		{"prompts", `DELETE FROM user_prompts WHERE project = ?1`},
		{"sessions", `DELETE FROM sessions WHERE project = ?1 AND NOT EXISTS (SELECT 1 FROM observations WHERE observations.session_id = sessions.id) AND NOT EXISTS (SELECT 1 FROM user_prompts WHERE user_prompts.session_id = sessions.id)`},
		{"pending_mutations", `DELETE FROM sync_mutations WHERE project = ?1 AND acked_at IS NULL`},
		{"deferred", `DELETE FROM sync_apply_deferred WHERE project = ?1`},
	}
	for _, step := range steps {
		res, err := tx.Exec(step.query, project)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step.key, err)
		}
		n, _ := res.RowsAffected()
		counts[step.key] = n
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return counts, nil
}

// ─── status ──────────────────────────────────────────────────────────────────

type teamPendingInfo struct {
	Count  int64
	Oldest time.Time
}

func teamPending(db *sql.DB, target string) (teamPendingInfo, error) {
	var info teamPendingInfo
	var oldest string
	err := db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(occurred_at), '') FROM sync_mutations
		WHERE target_key = ? AND source = ? AND acked_at IS NULL AND disposition = ?`,
		target, store.SyncSourceLocal, store.SyncMutationDispositionPending).Scan(&info.Count, &oldest)
	if err != nil {
		return info, err
	}
	info.Oldest = teamParseTime(oldest)
	return info, nil
}

func teamParseTime(v string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

func runTeamStatus(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("status", &tio)
	all := fs.Bool("all", false, "lista todas las activaciones")
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz status [--all] [--json]")
	}
	s, err := teamOpenStore(cfg)
	if err != nil {
		return tio.fail(teamExitUnexpected, "abrir la base local: %v", err)
	}
	defer s.Close()
	cwd, err := teamGetwd()
	if err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	res, resErr := mempfz.ResolveWithLookup(cwd, s.ActivationLookup)
	stateName := map[mempfz.State]string{mempfz.StateInactive: "INACTIVO", mempfz.StateCloned: "CLONADO", mempfz.StateActive: "ACTIVO"}[res.State]
	st, _ := teamReadState(cfg.DataDir)
	cc, _ := teamLoadSession(cfg.DataDir)
	target := autosync.DefaultConfig().TargetKey
	sync, err := s.GetSyncState(target)
	if err != nil {
		return tio.fail(teamExitUnexpected, "leer estado de sincronización: %v", err)
	}
	pending, err := teamPending(s.DB(), target)
	if err != nil {
		return tio.fail(teamExitUnexpected, "contar pendientes: %v", err)
	}
	activations, err := s.ListActivations()
	if err != nil {
		return tio.fail(teamExitUnexpected, "%v", err)
	}
	lastSync := ""
	if sync.LastSuccessAt != nil {
		lastSync = *sync.LastSuccessAt
	}
	out := map[string]any{
		"state": stateName, "directory": res.Dir, "project": res.Project, "root": res.Root,
		"username": st.Username, "role": st.Role, "server": cc.Server, "logged_in": cc.Token != "",
		"sync_phase": sync.Lifecycle, "last_sync": lastSync, "pending_uploads": pending.Count,
		"consecutive_failures": sync.ConsecutiveFailures,
	}
	if resErr != nil {
		out["config_error"] = resErr.Error()
	}
	if *all {
		out["activations"] = activations
	}
	if tio.json {
		tio.emit(out)
		return teamExitOK
	}
	tio.out("Estado:       %s", stateName)
	if res.Project != "" {
		tio.out("Proyecto:     %s", res.Project)
	}
	if resErr != nil {
		tio.out("Config:       %v", resErr)
	}
	tio.out("Usuario:      %s (%s)", teamOrDash(st.Username), teamOrDash(st.Role))
	tio.out("Servidor:     %s", teamOrDash(cc.Server))
	tio.out("Sincronizador: %s · última sincronización: %s · pendientes de subir: %d", sync.Lifecycle, teamOrDash(lastSync), pending.Count)
	if *all {
		sort.Slice(activations, func(i, j int) bool { return activations[i].RootPath < activations[j].RootPath })
		tio.out("Activaciones (%d):", len(activations))
		for _, a := range activations {
			tio.out("  %s → %s (desde %s por %s)", a.RootPath, a.Project, a.ActivatedAt, a.ActivatedBy)
		}
	}
	return teamExitOK
}

func teamOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// ─── sync ────────────────────────────────────────────────────────────────────

func runTeamSync(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("sync", &tio)
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz sync [--json]")
	}
	sess, err := teamLoadSession(cfg.DataDir)
	if err != nil {
		return tio.fail(teamExitNoSession, "no hay sesión válida: ejecuta mempfz login")
	}
	api := teamAPI{base: sess.Server, token: sess.Token}
	s, err := teamOpenStore(cfg)
	if err != nil {
		return tio.fail(teamExitUnexpected, "abrir la base local: %v", err)
	}
	defer s.Close()
	target := autosync.DefaultConfig().TargetKey
	owner := teamLeaseOwner("team-sync")
	if !teamAcquireLease(s, target, owner) {
		tio.debug("el daemon mantiene el lease; se continúa sin él")
	}
	defer func() { _ = s.ReleaseSyncLease(target, owner) }()

	uploaded, code := teamPushPending(tio, s, api, target)
	if code != teamExitOK {
		return code
	}
	downloaded, code := teamPullAll(tio, s, api, target)
	if code != teamExitOK {
		return code
	}
	_ = s.MarkSyncHealthy(target)
	if tio.json {
		tio.emit(map[string]any{"uploaded": uploaded, "downloaded": downloaded})
		return teamExitOK
	}
	tio.out("Sincronización completa: %d mutaciones subidas, %d descargadas.", uploaded, downloaded)
	return teamExitOK
}

func teamPushPending(tio teamIO, s *store.Store, api teamAPI, target string) (int, int) {
	if err := s.EnsureEnrolledProjectSyncMutations(context.Background()); err != nil {
		return 0, tio.fail(teamExitUnexpected, "reparar el diario de sincronización: %v", err)
	}
	highWater, err := s.MaxPendingSyncMutationSeq(target)
	if err != nil {
		return 0, tio.fail(teamExitUnexpected, "leer pendientes: %v", err)
	}
	uploaded := 0
	var after int64
	for after < highWater {
		pending, err := s.ListPendingSyncMutationsAfterSeq(target, after, 100)
		if err != nil {
			return uploaded, tio.fail(teamExitUnexpected, "listar pendientes: %v", err)
		}
		if len(pending) == 0 {
			break
		}
		byProject := map[string][]store.SyncMutation{}
		var order []string
		for _, m := range pending {
			if m.Seq <= after {
				return uploaded, tio.fail(teamExitUnexpected, "la paginación de pendientes no avanza")
			}
			after = m.Seq
			if m.Entity == store.SyncEntityPrompt || strings.TrimSpace(m.Project) == "" {
				continue
			}
			if _, ok := byProject[m.Project]; !ok {
				order = append(order, m.Project)
			}
			byProject[m.Project] = append(byProject[m.Project], m)
		}
		for _, project := range order {
			batch := byProject[project]
			entries := make([]remote.MutationEntry, len(batch))
			seqs := make([]int64, len(batch))
			for i, m := range batch {
				entries[i] = remote.MutationEntry{Project: m.Project, Entity: m.Entity, EntityKey: m.EntityKey, Op: m.Op, Payload: []byte(m.Payload)}
				seqs[i] = m.Seq
			}
			var result struct {
				AcceptedSeqs []int64 `json:"accepted_seqs"`
			}
			resp, err := api.call(http.MethodPost, "/sync/mutations/push", map[string]any{"entries": entries})
			if handled, code := teamHandleDisabledAccount(tio, s, resp); handled {
				return uploaded, code
			}
			if err != nil || resp.Status != http.StatusOK {
				return uploaded, tio.transportFail("subir cambios", resp, err)
			}
			if err := json.Unmarshal(resp.Body, &result); err != nil || len(result.AcceptedSeqs) != len(entries) {
				return uploaded, tio.fail(teamExitUnexpected, "el servidor aceptó %d de %d mutaciones del proyecto %q", len(result.AcceptedSeqs), len(entries), project)
			}
			if err := s.AckSyncMutationSeqs(target, seqs); err != nil {
				return uploaded, tio.fail(teamExitUnexpected, "confirmar subida: %v", err)
			}
			uploaded += len(entries)
		}
		if len(pending) < 100 {
			break
		}
	}
	return uploaded, teamExitOK
}

func teamPullAll(tio teamIO, s *store.Store, api teamAPI, target string) (int, int) {
	state, err := s.GetSyncState(target)
	if err != nil {
		return 0, tio.fail(teamExitUnexpected, "leer estado de sincronización: %v", err)
	}
	since := state.LastPulledSeq
	downloaded := 0
	for {
		page, resp, err := teamPullPage(api, since, 100)
		if handled, code := teamHandleDisabledAccount(tio, s, resp); handled {
			return downloaded, code
		}
		if page == nil {
			return downloaded, tio.transportFail("descargar cambios", resp, err)
		}
		for _, m := range page.Mutations {
			if err := s.ApplyPulledMutation(target, teamToStoreMutation(target, m)); err != nil {
				return downloaded, tio.fail(teamExitUnexpected, "aplicar mutación %d: %v", m.Seq, err)
			}
			downloaded++
			if m.Seq > since {
				since = m.Seq
			}
		}
		if !page.HasMore || len(page.Mutations) == 0 {
			return downloaded, teamExitOK
		}
	}
}

// teamHandleDisabledAccount wipes local memory when the server confirms the
// account was disabled. Token revocation (e.g. rotation) is intentionally not
// treated as a wipe trigger.
func teamHandleDisabledAccount(tio teamIO, s *store.Store, resp teamResp) (bool, int) {
	if resp.Status != http.StatusUnauthorized {
		return false, 0
	}
	if !strings.Contains(strings.ToLower(string(resp.Body)), "principal is disabled") {
		return false, 0
	}
	if err := s.WipeForDisabledAccount(); err != nil {
		return true, tio.fail(teamExitUnexpected, "la cuenta fue deshabilitada, pero no se pudo borrar la memoria local: %v", err)
	}
	tio.info("Cuenta deshabilitada en el servidor: se borró la memoria local y la sesión de este equipo.")
	return true, teamExitNoSession
}
