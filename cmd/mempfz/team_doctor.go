package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloud/autosync"
	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

type teamCheck struct {
	ID      string `json:"id"`
	Level   string `json:"level"`
	Message string `json:"message"`
	Fixed   bool   `json:"fixed,omitempty"`
}

var (
	teamDaemonBase = func() string { return fmt.Sprintf("http://127.0.0.1:%d", teamDaemonPort()) }
	teamPortFree   = func(port int) bool {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			return false
		}
		_ = l.Close()
		return true
	}
)

const (
	teamLevelOK   = "OK"
	teamLevelWarn = "WARN"
	teamLevelFail = "FAIL"
)

var teamSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}`),
}

func runTeamDoctor(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("doctor", &tio)
	fix := fs.Bool("fix", false, "aplica las correcciones automáticas")
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz doctor [--fix] [--json]")
	}
	d := &teamDoctor{cfg: cfg, tio: tio, fix: *fix}
	if s, err := teamOpenStore(cfg); err == nil {
		d.store = s
		defer s.Close()
	} else {
		d.storeErr = err
	}
	d.dr1()
	d.dr2()
	d.dr3()
	d.dr4()
	d.dr5()
	d.dr6()
	d.dr7()
	d.dr8()

	counts := map[string]int{}
	for _, c := range d.checks {
		counts[c.Level]++
	}
	if tio.json {
		tio.emit(map[string]any{"checks": d.checks, "summary": counts})
	} else {
		for _, c := range d.checks {
			tio.out("[%s] %s — %s", c.Level, c.ID, c.Message)
		}
		tio.out("Resumen: %d OK · %d WARN · %d FAIL", counts[teamLevelOK], counts[teamLevelWarn], counts[teamLevelFail])
	}
	if counts[teamLevelFail] > 0 {
		return teamExitUnexpected
	}
	return teamExitOK
}

type teamDoctor struct {
	cfg      store.Config
	tio      teamIO
	fix      bool
	store    *store.Store
	storeErr error
	checks   []teamCheck
}

func (d *teamDoctor) add(id, level, format string, args ...any) *teamCheck {
	d.checks = append(d.checks, teamCheck{ID: id, Level: level, Message: fmt.Sprintf(format, args...)})
	return &d.checks[len(d.checks)-1]
}

func (d *teamDoctor) needStore(id string) bool {
	if d.store != nil {
		return true
	}
	d.add(id, teamLevelFail, "no se pudo abrir la base local: %v", d.storeErr)
	return false
}

type teamHealth struct {
	reachable bool
	status    int
	service   string
}

func teamProbeDaemon() teamHealth {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(teamDaemonBase() + "/health")
	if err != nil {
		return teamHealth{}
	}
	defer resp.Body.Close()
	var body struct {
		Service string `json:"service"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return teamHealth{reachable: true, status: resp.StatusCode, service: body.Service}
}

func (h teamHealth) isDaemon() bool {
	return h.reachable && h.status == http.StatusOK && h.service != "" && h.service != "mempfz-cloud"
}

func (d *teamDoctor) syncProblem() string {
	if d.store == nil {
		return ""
	}
	st, err := d.store.GetSyncState(autosync.DefaultConfig().TargetKey)
	if err != nil {
		return ""
	}
	if st.Lifecycle == autosync.PhaseBackoff || st.ConsecutiveFailures >= 10 {
		return fmt.Sprintf("el sincronizador está en %s con %d fallos consecutivos", st.Lifecycle, st.ConsecutiveFailures)
	}
	return ""
}

func (d *teamDoctor) dr1() {
	h := teamProbeDaemon()
	problem := d.syncProblem()
	healthy := h.isDaemon() && problem == ""
	if healthy {
		d.add("DR1", teamLevelOK, "daemon activo en el puerto %d y sincronizador sin errores", teamDaemonPort())
		return
	}
	msg := fmt.Sprintf("daemon no disponible en el puerto %d", teamDaemonPort())
	if h.isDaemon() {
		msg = problem
	}
	if d.fix {
		_ = teamRestartDaemon(d.cfg)
		if teamWaitDaemon(teamDaemonPort(), 10*time.Second) {
			c := d.add("DR1", teamLevelOK, "%s; servicio reiniciado", msg)
			c.Fixed = true
			return
		}
	}
	d.add("DR1", teamLevelFail, "%s (ejecuta mempfz doctor --fix)", msg)
}

func (d *teamDoctor) dr2() {
	sess, err := teamLoadSession(d.cfg.DataDir)
	if err != nil {
		d.add("DR2", teamLevelFail, "no hay token: ejecuta mempfz login")
		return
	}
	api := teamAPI{base: sess.Server, token: sess.Token}
	resp, err := api.call(http.MethodGet, "/sync/pull?project=__mempfz_probe__", nil)
	switch {
	case err != nil:
		d.add("DR2", teamLevelWarn, "token presente pero no se pudo validar: %v", err)
	case resp.Status == http.StatusUnauthorized:
		d.add("DR2", teamLevelFail, "el servidor rechazó el token (401): ejecuta mempfz login")
	case resp.Status >= 500:
		d.add("DR2", teamLevelWarn, "token presente pero el servidor respondió %d", resp.Status)
	default:
		d.add("DR2", teamLevelOK, "token presente y aceptado por %s", sess.Server)
	}
}

func (d *teamDoctor) dr3() {
	if !d.needStore("DR3") {
		return
	}
	acts, err := d.store.ListActivations()
	if err != nil {
		d.add("DR3", teamLevelFail, "%v", err)
		return
	}
	var gone []string
	for _, a := range acts {
		if _, err := os.Stat(a.RootPath); os.IsNotExist(err) {
			gone = append(gone, a.RootPath)
		}
	}
	if len(gone) == 0 {
		d.add("DR3", teamLevelOK, "todas las activaciones apuntan a carpetas existentes")
		return
	}
	if !d.fix {
		d.add("DR3", teamLevelWarn, "%d activaciones apuntan a carpetas que ya no existen: %s (usa --fix para limpiarlas)", len(gone), strings.Join(gone, ", "))
		return
	}
	for _, root := range gone {
		project, _, err := d.store.UnregisterActivation(root)
		if err != nil {
			d.add("DR3", teamLevelFail, "limpiar %s: %v", root, err)
			return
		}
		if active, err := d.store.IsProjectActivated(project); err == nil && !active {
			_ = d.store.UnenrollProject(project)
		}
	}
	_ = d.store.RefreshActivationCache()
	c := d.add("DR3", teamLevelOK, "%d activaciones huérfanas eliminadas", len(gone))
	c.Fixed = true
}

func teamQueryIDs(db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id any
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, fmt.Sprint(teamAnyString(id)))
	}
	return ids, rows.Err()
}

func teamAnyString(v any) string {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func (d *teamDoctor) dr4() {
	if !d.needStore("DR4") {
		return
	}
	db := d.store.DB()
	const notActive = `project IS NOT NULL AND project != '' AND project NOT IN (SELECT project FROM mempfz_activations)`
	var found []string
	for _, tbl := range []struct{ label, table string }{{"observaciones", "observations"}, {"sesiones", "sessions"}, {"prompts", "user_prompts"}} {
		ids, err := teamQueryIDs(db, `SELECT id FROM `+tbl.table+` WHERE `+notActive+` ORDER BY rowid LIMIT 25`)
		if err != nil {
			d.add("DR4", teamLevelFail, "consultar %s: %v", tbl.label, err)
			return
		}
		if len(ids) > 0 {
			found = append(found, fmt.Sprintf("%s: %s", tbl.label, strings.Join(ids, ", ")))
		}
	}
	if len(found) == 0 {
		d.add("DR4", teamLevelOK, "no hay filas locales de proyectos no activados")
		return
	}
	d.add("DR4", teamLevelFail, "filas de proyectos no activados (la puerta falló o son datos previos). IDs → %s", strings.Join(found, " · "))
}

func (d *teamDoctor) dr5() {
	if !d.needStore("DR5") {
		return
	}
	rows, err := d.store.DB().Query(`SELECT id, COALESCE(title,''), content FROM observations
		WHERE deleted_at IS NULL AND project IN (SELECT project FROM mempfz_activations)
		ORDER BY id DESC LIMIT 1000`)
	if err != nil {
		d.add("DR5", teamLevelFail, "consultar observaciones: %v", err)
		return
	}
	defer rows.Close()
	var hits []string
	for rows.Next() {
		var id int64
		var title, content string
		if err := rows.Scan(&id, &title, &content); err != nil {
			d.add("DR5", teamLevelFail, "leer observación: %v", err)
			return
		}
		for _, re := range teamSecretPatterns {
			if re.MatchString(title) || re.MatchString(content) {
				hits = append(hits, strconv.FormatInt(id, 10))
				break
			}
		}
	}
	if len(hits) == 0 {
		d.add("DR5", teamLevelOK, "sin posibles secretos en las últimas 1000 memorias de proyectos activos")
		return
	}
	d.add("DR5", teamLevelFail, "posibles secretos en las observaciones %s; bórralas con mem_delete (id) y rota la credencial expuesta", strings.Join(hits, ", "))
}

func (d *teamDoctor) dr6() {
	path := cloudconfig.Path(d.cfg.DataDir)
	var problems []string
	info, err := os.Stat(path)
	if err == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		problems = append(problems, fmt.Sprintf("cloud.json tiene permisos %o (debe ser 600)", info.Mode().Perm()))
	}
	envSet := strings.TrimSpace(os.Getenv(cloudconfig.EnvCloudToken)) != "" || strings.TrimSpace(os.Getenv("MEMPFZ_CLOUD_TOKEN")) != ""
	if envSet {
		problems = append(problems, "hay un token en una variable de entorno (quítalo y usa mempfz login)")
	}
	if len(problems) == 0 {
		d.add("DR6", teamLevelOK, "cloud.json con permisos correctos y sin token en el entorno")
		return
	}
	if d.fix && err == nil && info.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		if chmodErr := os.Chmod(path, 0o600); chmodErr == nil {
			problems = problems[1:]
			if len(problems) == 0 {
				c := d.add("DR6", teamLevelOK, "permisos de cloud.json corregidos a 600")
				c.Fixed = true
				return
			}
		}
	}
	d.add("DR6", teamLevelWarn, "%s", strings.Join(problems, "; "))
}

func (d *teamDoctor) dr7() {
	h := teamProbeDaemon()
	switch {
	case h.isDaemon():
		d.add("DR7", teamLevelOK, "el puerto %d lo usa el daemon", teamDaemonPort())
	case h.reachable:
		d.add("DR7", teamLevelFail, "el puerto %d lo ocupa otro servicio (service=%q, HTTP %d); libéralo o define MEMPFZ_PORT", teamDaemonPort(), h.service, h.status)
	case !teamPortFree(teamDaemonPort()):
		d.add("DR7", teamLevelFail, "el puerto %d lo ocupa otro proceso que no responde como el daemon", teamDaemonPort())
	default:
		d.add("DR7", teamLevelOK, "el puerto %d está libre", teamDaemonPort())
	}
}

func (d *teamDoctor) dr8() {
	if !d.needStore("DR8") {
		return
	}
	pending, err := teamPending(d.store.DB(), autosync.DefaultConfig().TargetKey)
	if err != nil {
		d.add("DR8", teamLevelFail, "contar pendientes: %v", err)
		return
	}
	if pending.Count == 0 || pending.Oldest.IsZero() || time.Since(pending.Oldest) < 10*time.Minute {
		d.add("DR8", teamLevelOK, "%d mutaciones pendientes, ninguna con más de 10 min", pending.Count)
		return
	}
	age := time.Since(pending.Oldest).Round(time.Minute)
	if !d.fix {
		d.add("DR8", teamLevelWarn, "%d mutaciones llevan hasta %s sin subir (usa mempfz sync o --fix)", pending.Count, age)
		return
	}
	var outBuf, errBuf bytes.Buffer
	oldOut, oldErr := teamStdout, teamStderr
	teamStdout, teamStderr = &outBuf, &errBuf
	code := runTeamSync(d.cfg, []string{"--json"})
	teamStdout, teamStderr = oldOut, oldErr
	if code == teamExitOK {
		c := d.add("DR8", teamLevelOK, "pendientes sincronizados con mempfz sync")
		c.Fixed = true
		return
	}
	detail := strings.TrimSpace(errBuf.String())
	if detail == "" {
		detail = strings.TrimSpace(outBuf.String())
	}
	d.add("DR8", teamLevelWarn, "%d mutaciones llevan hasta %s sin subir; mempfz sync falló (exit %d): %s", pending.Count, age, code, detail)
}
