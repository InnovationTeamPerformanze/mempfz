package main

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/InnovationTeamPerformanze/mempfz/internal/setup"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

const teamServiceLabel = "dev.mempfz.daemon"

// Seams replaced by tests.
var (
	teamHome         = os.UserHomeDir
	teamExecutable   = os.Executable
	teamSetupInstall = setup.Install
	teamRunCommand   = func(name string, args ...string) error {
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}
)

const teamSkillBody = `---
name: mempfz
description: Activa y usa MemPFZ, la memoria compartida del equipo, solo cuando el usuario lo pida.
---

# MemPFZ

MemPFZ comparte la memoria de los agentes entre las personas del equipo, proyecto por proyecto.

## Regla principal

- "Activar MemPFZ", "iniciar MemPFZ" o "usar MemPFZ en este proyecto" significa **ejecutar ` + "`mempfz init`" + ` en la raíz del proyecto**.
- Nunca actives MemPFZ por tu cuenta ni como efecto secundario de otra tarea. No existe una herramienta MCP para activar: la activación es siempre un comando explícito que pide el usuario.
- Si el proyecto es nuevo, ` + "`mempfz init`" + ` exige un admin y --members u1,u2 o --all-members; pregunta al usuario a quién dar acceso en vez de elegir.

## Comandos útiles

- ` + "`mempfz status`" + ` — estado de la carpeta actual (INACTIVO, CLONADO o ACTIVO), usuario y sincronización.
- ` + "`mempfz doctor`" + ` — diagnóstico; con ` + "`--fix`" + ` repara lo que se puede.
- ` + "`mempfz sync`" + ` — fuerza una sincronización inmediata.
- ` + "`mempfz leave`" + ` — desactiva el proyecto en esta máquina (` + "`--purge`" + ` borra además la memoria local).

## Privacidad

No guardes secretos, contraseñas ni datos personales en las memorias. Usa scope: personal para notas que no deben salir de la máquina.
`

func teamDetectAgents() []string {
	var found []string
	for _, a := range setup.SupportedAgents() {
		if _, err := exec.LookPath(a.Name); err == nil {
			found = append(found, a.Name)
			continue
		}
		if dir := strings.TrimSpace(a.InstallDir); dir != "" {
			if _, err := os.Stat(filepath.Dir(dir)); err == nil {
				found = append(found, a.Name)
			}
		}
	}
	return found
}

type teamInstallReport struct {
	Agents  []string `json:"agents"`
	Failed  []string `json:"failed,omitempty"`
	Skill   string   `json:"skill"`
	Service string   `json:"service"`
}

func runTeamInstall(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("install", &tio)
	agentsFlag := fs.String("agents", "", "agentes separados por comas")
	noService := fs.Bool("no-service", false, "no instalar el servicio del daemon")
	promptLogin := fs.Bool("prompt-login", false, "pedir y validar el token de acceso contra el servidor")
	noLoginPrompt := fs.Bool("no-login-prompt", false, "omitir la petición interactiva de token")
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz install [--agents a,b,c] [--no-service] [--prompt-login] [--json]")
	}

	supported := map[string]bool{}
	for _, a := range setup.SupportedAgents() {
		supported[a.Name] = true
	}
	var agents []string
	if strings.TrimSpace(*agentsFlag) != "" {
		agents = teamSplitMembers(*agentsFlag)
		for _, name := range agents {
			if !supported[name] {
				return tio.fail(teamExitUsage, "agente desconocido %q", name)
			}
		}
	} else {
		agents = teamDetectAgents()
	}

	report := teamInstallReport{Agents: []string{}, Service: "omitido"}
	for _, name := range agents {
		if _, err := teamSetupInstall(name); err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		report.Agents = append(report.Agents, name)
	}

	skill := filepath.Join(cfg.DataDir, "skills", "mempfz", "SKILL.md")
	if err := teamEnsureDataDir(cfg.DataDir); err != nil {
		return tio.fail(teamExitUnexpected, "crear %s: %v", cfg.DataDir, err)
	}
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		return tio.fail(teamExitUnexpected, "crear carpeta de la skill: %v", err)
	}
	if err := teamAtomicWrite(skill, []byte(teamSkillBody), 0o644); err != nil {
		return tio.fail(teamExitUnexpected, "escribir la skill: %v", err)
	}
	report.Skill = skill

	if !*noService {
		path, err := teamInstallService(cfg)
		if err != nil {
			report.Failed = append(report.Failed, "servicio: "+err.Error())
			report.Service = "error"
		} else {
			report.Service = path
		}
	}

	loggedIn := false
	if *promptLogin && !*noLoginPrompt {
		loggedIn = teamPromptLogin(cfg, tio)
	}

	code := teamExitOK
	if tio.json {
		tio.emit(report)
		return code
	}
	tio.out("Agentes integrados (%d): %s", len(report.Agents), teamOrDash(strings.Join(report.Agents, ", ")))
	tio.out("Skill: %s", skill)
	tio.out("Servicio: %s", report.Service)
	for _, f := range report.Failed {
		tio.info("aviso: %s", f)
	}
	if loggedIn {
		tio.out("Todo queda inerte: no se activó ningún proyecto. Ejecuta mempfz init dentro de cada proyecto del equipo.")
	} else {
		tio.out("Todo queda inerte: no se activó ningún proyecto. Ejecuta mempfz login y luego mempfz init en cada proyecto.")
	}
	return code
}

func teamPlistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", teamServiceLabel+".plist")
}

func teamUnitPath(home string) string {
	return filepath.Join(home, ".config", "systemd", "user", teamServiceLabel+".service")
}

func teamPlist(bin, dataDir string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>serve</string></array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>MEMPFZ_CLOUD_AUTOSYNC</key><string>1</string>
    <key>MEMPFZ_DATA_DIR</key><string>%s</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, teamServiceLabel, html.EscapeString(bin), html.EscapeString(dataDir),
		html.EscapeString(filepath.Join(dataDir, "logs", "serve.out.log")), html.EscapeString(filepath.Join(dataDir, "logs", "serve.err.log")))
}

func teamSystemdUnit(bin, dataDir string) string {
	return fmt.Sprintf(`[Unit]
Description=MemPFZ daemon

[Service]
ExecStart=%s serve
Environment=MEMPFZ_CLOUD_AUTOSYNC=1
Environment=MEMPFZ_DATA_DIR=%s
Restart=always

[Install]
WantedBy=default.target
`, bin, dataDir)
}

func teamInstallService(cfg store.Config) (string, error) {
	bin, err := teamExecutable()
	if err != nil {
		return "", fmt.Errorf("localizar el ejecutable: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "logs"), 0o700); err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		home, err := teamHome()
		if err != nil {
			return "", err
		}
		path := teamPlistPath(home)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := teamAtomicWrite(path, []byte(teamPlist(bin, cfg.DataDir)), 0o644); err != nil {
			return "", err
		}
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = teamRunCommand("launchctl", "bootout", domain+"/"+teamServiceLabel)
		if err := teamRunCommand("launchctl", "bootstrap", domain, path); err != nil {
			return path + " (escrito; launchctl falló: " + err.Error() + ")", nil
		}
		return path, nil
	case "linux":
		home, err := teamHome()
		if err != nil {
			return "", err
		}
		path := teamUnitPath(home)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := teamAtomicWrite(path, []byte(teamSystemdUnit(bin, cfg.DataDir)), 0o644); err != nil {
			return "", err
		}
		_ = teamRunCommand("systemctl", "--user", "daemon-reload")
		if err := teamRunCommand("systemctl", "--user", "enable", "--now", teamServiceLabel+".service"); err != nil {
			return path + " (escrito; systemctl falló: " + err.Error() + ")", nil
		}
		return path, nil
	case "windows":
		command := fmt.Sprintf(`cmd /c "set MEMPFZ_CLOUD_AUTOSYNC=1&& set MEMPFZ_DATA_DIR=%s&& \"%s\" serve"`, cfg.DataDir, bin)
		script := fmt.Sprintf(`schtasks /Create /F /TN '%s' /SC ONLOGON /TR '%s'; schtasks /Run /TN '%s'`,
			teamServiceLabel, strings.ReplaceAll(command, "'", "''"), teamServiceLabel)
		if err := teamRunCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", script); err != nil {
			return "", err
		}
		return "tarea programada " + teamServiceLabel, nil
	}
	return "", fmt.Errorf("sistema no soportado: %s", runtime.GOOS)
}

// teamRestartService restarts the installed service. handled is false when no
// service is installed, so the caller falls back to a detached daemon.
func teamRestartService() (handled bool, err error) {
	home, herr := teamHome()
	if herr != nil {
		return false, nil
	}
	switch runtime.GOOS {
	case "darwin":
		if _, serr := os.Stat(teamPlistPath(home)); serr != nil {
			return false, nil
		}
		return true, teamRunCommand("launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/%s", os.Getuid(), teamServiceLabel))
	case "linux":
		if _, serr := os.Stat(teamUnitPath(home)); serr != nil {
			return false, nil
		}
		return true, teamRunCommand("systemctl", "--user", "restart", teamServiceLabel+".service")
	}
	return false, nil
}
