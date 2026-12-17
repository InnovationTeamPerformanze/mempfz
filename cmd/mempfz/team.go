package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/InnovationTeamPerformanze/mempfz/internal/cloudconfig"
	"github.com/InnovationTeamPerformanze/mempfz/internal/mempfz"
	"github.com/InnovationTeamPerformanze/mempfz/internal/store"
)

// Exit codes of the team CLI (SPEC §7).
const (
	teamExitOK          = 0
	teamExitUnexpected  = 1
	teamExitUsage       = 2
	teamExitNotProject  = 3
	teamExitNoSession   = 4
	teamExitForbidden   = 5
	teamExitVersion     = 6
	teamExitUnreachable = 7
	teamExitConflict    = 8
)

const teamStateFile = "state.json"

// Seams replaced by tests.
var (
	teamStdin      io.Reader = os.Stdin
	teamStdout     io.Writer = os.Stdout
	teamStderr     io.Writer = os.Stderr
	teamHTTPClient           = &http.Client{Timeout: 30 * time.Second}
	teamGetwd                = os.Getwd
	teamOpenStore            = func(cfg store.Config) (*store.Store, error) { return store.New(cfg) }
)

// teamState is <DataDir>/state.json.
type teamState struct {
	Version  int    `json:"version"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

// teamIO carries the output mode shared by every team command.
type teamIO struct {
	json    bool
	verbose bool
}

func (t teamIO) out(format string, args ...any) {
	if t.json {
		return
	}
	fmt.Fprintf(teamStdout, format+"\n", args...)
}

func (t teamIO) info(format string, args ...any) {
	if t.json {
		return
	}
	fmt.Fprintf(teamStderr, format+"\n", args...)
}

func (t teamIO) debug(format string, args ...any) {
	if t.verbose {
		fmt.Fprintf(teamStderr, "[verbose] "+format+"\n", args...)
	}
}

func (t teamIO) emit(v any) {
	enc := json.NewEncoder(teamStdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func (t teamIO) fail(code int, format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	if t.json {
		t.emit(map[string]any{"error": msg, "exit_code": code})
		return code
	}
	fmt.Fprintln(teamStderr, msg)
	return code
}

// newTeamFlags builds a quiet FlagSet with the shared --json and --verbose flags.
func newTeamFlags(name string, tio *teamIO) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&tio.json, "json", false, "salida JSON")
	fs.BoolVar(&tio.verbose, "verbose", false, "salida detallada")
	return fs
}

// parseTeamFlags parses flags interleaved with positional arguments.
func parseTeamFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func teamMaskToken(token string) string {
	token = strings.TrimSpace(token)
	if len(token) <= 8 {
		return "…"
	}
	return token[:4] + "…" + token[len(token)-4:]
}

func teamDaemonPort() int {
	if v := strings.TrimSpace(os.Getenv("MEMPFZ_PORT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
			return n
		}
	}
	return mempfz.DefaultPort
}

func teamAtomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}

func teamEnsureDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

func teamWriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return teamAtomicWrite(path, append(data, '\n'), 0o600)
}

func teamWriteCloud(dataDir, server, token string) error {
	if err := teamEnsureDataDir(dataDir); err != nil {
		return err
	}
	return teamWriteJSON(cloudconfig.Path(dataDir), cloudconfig.Config{ServerURL: server, Token: token})
}

func teamReadState(dataDir string) (teamState, error) {
	var st teamState
	data, err := os.ReadFile(filepath.Join(dataDir, teamStateFile))
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(data, &st)
	return st, err
}

// teamSession is the validated login session of this machine.
type teamSession struct {
	Server   string
	Token    string
	Username string
	Role     string
}

var errTeamNoSession = errors.New("sin sesión: ejecuta mempfz login")

func teamLoadSession(dataDir string) (teamSession, error) {
	cc, err := cloudconfig.Load(dataDir)
	if err != nil {
		return teamSession{}, fmt.Errorf("leer cloud.json: %w", err)
	}
	server := strings.TrimSpace(cc.ServerURL)
	token := strings.TrimSpace(cc.Token)
	if server == "" || token == "" {
		return teamSession{}, errTeamNoSession
	}
	st, _ := teamReadState(dataDir)
	return teamSession{Server: server, Token: token, Username: st.Username, Role: st.Role}, nil
}

// teamAPI is a minimal Bearer client for the cloud REST API.
type teamAPI struct {
	base  string
	token string
}

type teamResp struct {
	Status int
	Body   []byte
}

type teamNetError struct{ err error }

func (e *teamNetError) Error() string { return "servidor inaccesible: " + e.err.Error() }
func (e *teamNetError) Unwrap() error { return e.err }

func (a teamAPI) call(method, path string, body any) (teamResp, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return teamResp{}, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		return teamResp{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := teamHTTPClient.Do(req)
	if err != nil {
		return teamResp{}, &teamNetError{err: sanitizeTeamURLError(err)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return teamResp{}, &teamNetError{err: err}
	}
	return teamResp{Status: resp.StatusCode, Body: data}, nil
}

func sanitizeTeamURLError(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		return uerr.Err
	}
	return err
}

func (a teamAPI) getJSON(path string, out any) (teamResp, error) {
	r, err := a.call(http.MethodGet, path, nil)
	if err != nil {
		return r, err
	}
	if r.Status == http.StatusOK && out != nil {
		if err := json.Unmarshal(r.Body, out); err != nil {
			return r, fmt.Errorf("respuesta inválida del servidor: %w", err)
		}
	}
	return r, nil
}

// teamExitForStatus maps an unexpected HTTP status to a CLI exit code.
func teamExitForStatus(status int) int {
	switch {
	case status == http.StatusUnauthorized:
		return teamExitNoSession
	case status == http.StatusForbidden:
		return teamExitForbidden
	case status == http.StatusBadRequest:
		return teamExitUsage
	case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
		return teamExitUnreachable
	default:
		return teamExitUnexpected
	}
}

// teamErrExit converts a transport/status error into an exit code with a message.
func (t teamIO) transportFail(op string, resp teamResp, err error) int {
	var netErr *teamNetError
	if errors.As(err, &netErr) {
		return t.fail(teamExitUnreachable, "%s: %v", op, err)
	}
	if err != nil {
		return t.fail(teamExitUnexpected, "%s: %v", op, err)
	}
	return t.fail(teamExitForStatus(resp.Status), "%s: el servidor respondió %d %s", op, resp.Status, teamErrorDetail(resp.Body))
}

func teamErrorDetail(body []byte) string {
	var env struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &env) == nil {
		if env.Message != "" {
			return env.Message
		}
		if env.Error != "" {
			return env.Error
		}
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// ─── Daemon seams ────────────────────────────────────────────────────────────

var teamRestartDaemon = teamRestartDaemonDefault

var teamWaitDaemon = func(port int, timeout time.Duration) bool {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for {
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if err == nil {
			ok := resp.StatusCode == http.StatusOK
			resp.Body.Close()
			if ok {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func teamRestartDaemonDefault(cfg store.Config) error {
	if handled, err := teamRestartService(); handled {
		return err
	}
	return cmdRestart(cfg, []string{"-p", strconv.Itoa(teamDaemonPort())})
}

func (t teamIO) restartDaemon(cfg store.Config) bool {
	port := teamDaemonPort()
	if err := teamRestartDaemon(cfg); err != nil {
		t.info("aviso: no se pudo reiniciar el daemon: %v", err)
	}
	if !teamWaitDaemon(port, 10*time.Second) {
		t.info("aviso: el daemon no respondió en el puerto %d tras 10 s; ejecuta mempfz doctor", port)
		return false
	}
	return true
}

// ─── Login / logout ──────────────────────────────────────────────────────────

func teamReadToken(fromStdin bool) (string, error) {
	if fromStdin {
		data, err := io.ReadAll(io.LimitReader(teamStdin, 4096))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	}
	if f, ok := teamStdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprint(teamStderr, "Token: ")
			noEcho := exec.Command("stty", "-echo")
			noEcho.Stdin = f
			_ = noEcho.Run()
			defer func() {
				restore := exec.Command("stty", "echo")
				restore.Stdin = f
				_ = restore.Run()
				fmt.Fprintln(teamStderr)
			}()
		}
	}
	line, err := bufio.NewReader(io.LimitReader(teamStdin, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func runTeamLogin(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("login", &tio)
	server := fs.String("server", "", "URL https del servidor")
	username := fs.String("username", "", "usuario")
	tokenStdin := fs.Bool("token-stdin", false, "leer el token desde stdin")
	pos, err := parseTeamFlags(fs, args)
	if err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz login --server <url> --username <usuario> [--token-stdin] (el token nunca se pasa por argumentos)")
	}
	*server = strings.TrimSpace(*server)
	*username = strings.TrimSpace(*username)
	if *server == "" || *username == "" {
		return tio.fail(teamExitUsage, "faltan --server y --username")
	}
	if err := mempfz.ValidateServerURL(*server); err != nil {
		return tio.fail(teamExitUsage, "servidor inválido: %v", err)
	}
	token, err := teamReadToken(*tokenStdin)
	if err != nil || token == "" {
		return tio.fail(teamExitUsage, "no se recibió ningún token (usa: echo '<TOKEN>' | mempfz login ... --token-stdin)")
	}

	anon := teamAPI{base: *server}
	health, err := anon.call(http.MethodGet, "/health", nil)
	if err != nil || health.Status != http.StatusOK {
		if err == nil {
			err = fmt.Errorf("/health respondió %d", health.Status)
		}
		return tio.fail(teamExitUnreachable, "servidor inaccesible (%s): %v", *server, err)
	}

	api := teamAPI{base: *server, token: token}
	probe, err := api.call(http.MethodGet, "/sync/pull?project=__mempfz_probe__", nil)
	if err != nil {
		return tio.transportFail("validar token", probe, err)
	}
	// 403 on the probe project means the token authenticated but holds no grant
	// for the (never granted) probe project; only 401 proves a bad token.
	if probe.Status == http.StatusUnauthorized {
		if strings.Contains(strings.ToLower(string(probe.Body)), "principal is disabled") {
			if s, openErr := teamOpenStore(cfg); openErr == nil {
				_ = s.WipeForDisabledAccount()
				_ = s.Close()
			}
			return tio.fail(teamExitNoSession, "cuenta deshabilitada en el servidor: se borró la memoria local de este equipo")
		}
		return tio.fail(teamExitNoSession, "token inválido o revocado (401)")
	}
	if probe.Status >= 500 {
		return tio.transportFail("validar token", probe, nil)
	}

	adm, err := api.call(http.MethodGet, "/admin/users", nil)
	if err != nil {
		return tio.transportFail("deducir rol", adm, err)
	}
	role := ""
	switch adm.Status {
	case http.StatusOK:
		role = "admin"
	case http.StatusForbidden:
		role = "member"
	case http.StatusUnauthorized:
		return tio.fail(teamExitNoSession, "token inválido o revocado (401)")
	default:
		return tio.transportFail("deducir rol", adm, nil)
	}

	if err := teamWriteCloud(cfg.DataDir, *server, token); err != nil {
		return tio.fail(teamExitUnexpected, "escribir cloud.json: %v", err)
	}
	if err := teamWriteJSON(filepath.Join(cfg.DataDir, teamStateFile), teamState{Version: 1, Username: *username, Role: role}); err != nil {
		return tio.fail(teamExitUnexpected, "escribir state.json: %v", err)
	}
	daemonOK := tio.restartDaemon(cfg)

	if tio.json {
		tio.emit(map[string]any{"server": *server, "username": *username, "role": role, "token": teamMaskToken(token), "daemon": daemonOK})
		return teamExitOK
	}
	tio.out("Sesión iniciada en %s como %s (%s). Token %s.", *server, *username, role, teamMaskToken(token))
	tio.out("Siguiente paso, dentro de cada proyecto del equipo: mempfz init")
	return teamExitOK
}

func runTeamLogout(cfg store.Config, args []string) int {
	var tio teamIO
	fs := newTeamFlags("logout", &tio)
	if pos, err := parseTeamFlags(fs, args); err != nil || len(pos) > 0 {
		return tio.fail(teamExitUsage, "uso: mempfz logout [--json]")
	}
	cc, err := cloudconfig.Load(cfg.DataDir)
	if err != nil {
		return tio.fail(teamExitUnexpected, "leer cloud.json: %v", err)
	}
	if err := teamWriteCloud(cfg.DataDir, cc.ServerURL, ""); err != nil {
		return tio.fail(teamExitUnexpected, "escribir cloud.json: %v", err)
	}
	daemonOK := tio.restartDaemon(cfg)
	if tio.json {
		tio.emit(map[string]any{"logged_out": true, "server": cc.ServerURL, "daemon": daemonOK})
		return teamExitOK
	}
	tio.out("Sesión cerrada. El token se eliminó de este equipo.")
	return teamExitOK
}
