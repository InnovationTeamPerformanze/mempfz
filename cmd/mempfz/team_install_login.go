package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

// teamPromptLogin asks for server + access token during interactive install,
// validates them against the cloud server and stores the session. The token
// input is not echoed. Returns true when a valid session was saved.
func teamPromptLogin(cfg store.Config, tio teamIO) bool {
	if tio.json {
		return false
	}
	cc, err := cloudconfig.Load(cfg.DataDir)
	if err == nil && strings.TrimSpace(cc.Token) != "" && strings.TrimSpace(cc.ServerURL) != "" {
		tio.out("Sesión ya configurada en %s.", cc.ServerURL)
		return true
	}
	var tty *os.File
	if info, statErr := os.Stdin.Stat(); statErr == nil && info.Mode()&os.ModeCharDevice != 0 {
		tty = os.Stdin
	} else {
		f, openErr := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if openErr != nil {
			tio.info("aviso: no hay terminal interactiva para pedir el token; ejecuta mempfz login más tarde.")
			return false
		}
		tty = f
		defer func() { _ = f.Close() }()
	}
	reader := bufio.NewReader(tty)
	defaultServer := strings.TrimSpace(os.Getenv("MEMPFZ_INSTALL_SERVER"))
	if mempfz.ValidateServerURL(defaultServer) != nil {
		defaultServer = ""
	}
	server := defaultServer

	fmt.Fprintln(tty, "")
	fmt.Fprintln(tty, "Conexión con el servidor MemPFZ")
	fmt.Fprintln(tty, "Valida tu token ahora para dejar este equipo listo (Enter vacío para omitir).")
	for attempt := 0; attempt < 3; attempt++ {
		if server == "" {
			fmt.Fprint(tty, "Servidor (https://...): ")
			line, readErr := reader.ReadString('\n')
			if readErr != nil && strings.TrimSpace(line) == "" {
				return false
			}
			server = strings.TrimSpace(line)
		} else {
			fmt.Fprintf(tty, "Servidor [%s]: ", server)
			line, readErr := reader.ReadString('\n')
			if readErr != nil && strings.TrimSpace(line) == "" {
				return false
			}
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				server = trimmed
			}
		}
		if err := mempfz.ValidateServerURL(server); err != nil {
			fmt.Fprintf(tty, "Servidor inválido: %v\n", err)
			server = ""
			continue
		}
		fmt.Fprint(tty, "Token de acceso (no se mostrará, Enter para omitir): ")
		var token string
		if data, readErr := term.ReadPassword(tty.Fd()); readErr == nil {
			fmt.Fprintln(tty)
			token = strings.TrimSpace(string(data))
		} else {
			fmt.Fprintln(tty)
			line, lineErr := reader.ReadString('\n')
			if lineErr != nil && strings.TrimSpace(line) == "" {
				return false
			}
			token = strings.TrimSpace(line)
		}
		if token == "" {
			fmt.Fprintln(tty, "Instalación sin sesión. Cuando tengas tu token ejecuta: mempfz login")
			return false
		}
		session, validateErr := teamValidateInstallToken(server, token)
		if validateErr != nil {
			fmt.Fprintf(tty, "No se pudo validar la conexión: %v\n", validateErr)
			continue
		}
		if err := teamWriteCloud(cfg.DataDir, server, token); err != nil {
			fmt.Fprintf(tty, "No se pudo guardar cloud.json: %v\n", err)
			return false
		}
		if err := teamWriteJSON(filepath.Join(cfg.DataDir, teamStateFile), teamState{Version: 1, Username: session.Username, Role: session.Role}); err != nil {
			fmt.Fprintf(tty, "No se pudo guardar state.json: %v\n", err)
			return false
		}
		tio.out("Conexión validada con %s como %s (%s).", server, session.Username, session.Role)
		tio.out("Siguiente paso, dentro de cada proyecto del equipo: mempfz init")
		_ = tio.restartDaemon(cfg)
		return true
	}
	fmt.Fprintln(tty, "No se pudo validar el acceso; la instalación sigue inerte. Ejecuta mempfz login cuando quieras.")
	return false
}

func teamValidateInstallToken(server, token string) (teamSession, error) {
	anon := teamAPI{base: server}
	health, err := anon.call(http.MethodGet, "/health", nil)
	if err != nil || health.Status != http.StatusOK {
		if err == nil {
			err = fmt.Errorf("/health respondió %d", health.Status)
		}
		return teamSession{}, fmt.Errorf("servidor inaccesible (%s): %v", server, err)
	}
	api := teamAPI{base: server, token: token}
	probe, err := api.call(http.MethodGet, "/sync/pull?project=__mempfz_probe__", nil)
	if err != nil {
		return teamSession{}, fmt.Errorf("no se pudo contactar el servidor: %v", err)
	}
	switch {
	case probe.Status == http.StatusUnauthorized:
		return teamSession{}, fmt.Errorf("token inválido, revocado o cuenta deshabilitada (401)")
	case probe.Status >= 500:
		return teamSession{}, fmt.Errorf("el servidor respondió %d", probe.Status)
	}
	me, err := api.call(http.MethodGet, "/me", nil)
	if err != nil {
		return teamSession{}, fmt.Errorf("no se pudo obtener el usuario: %v", err)
	}
	if me.Status == http.StatusUnauthorized {
		return teamSession{}, fmt.Errorf("token inválido o cuenta deshabilitada (401)")
	}
	if me.Status != http.StatusOK {
		return teamSession{}, fmt.Errorf("el servidor no confirmó tu cuenta (%d)", me.Status)
	}
	var payload struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if err := json.Unmarshal(me.Body, &payload); err != nil {
		return teamSession{}, fmt.Errorf("respuesta de identidad inválida")
	}
	username := strings.TrimSpace(payload.Username)
	role := strings.TrimSpace(payload.Role)
	if username == "" || (role != "admin" && role != "member") {
		return teamSession{}, fmt.Errorf("el servidor devolvió una identidad incompleta")
	}
	return teamSession{Server: server, Token: token, Username: username, Role: role}, nil
}
