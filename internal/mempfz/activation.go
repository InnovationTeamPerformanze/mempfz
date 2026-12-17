package mempfz

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// State is the activation state of a project on this machine.
type State string

const (
	StateInactive State = "INACTIVE"
	StateCloned   State = "CLONED"
	StateActive   State = "ACTIVE"
)

// ErrNotActivated is returned by the gate when the directory is not ACTIVE.
type ErrNotActivated struct {
	State State
	Dir   string
}

func (e *ErrNotActivated) Error() string {
	return fmt.Sprintf("MemPFZ %s en %s", strings.ToLower(string(e.State)), e.Dir)
}

// Is matches any ErrNotActivated regardless of state or directory.
func (e *ErrNotActivated) Is(target error) bool {
	_, ok := target.(*ErrNotActivated)
	return ok
}

// IsNotActivated reports whether err is an ErrNotActivated.
func IsNotActivated(err error) bool {
	var target *ErrNotActivated
	return errors.As(err, &target)
}

// ErrProjectMismatch is returned when an explicit project differs from the active project.
var ErrProjectMismatch = errors.New("project_mismatch")

// Resolution is the result of resolving activation state for an operation directory.
type Resolution struct {
	State   State
	Dir     string
	Root    string
	Config  *Config
	Project string
}

// Activation is one row of mempfz_activations and one entry in activations.cache.
type Activation struct {
	RootPath    string `json:"root_path"`
	Project     string `json:"project"`
	ActivatedAt string `json:"activated_at"`
	ActivatedBy string `json:"activated_by"`
}

// LookupFunc reports whether root+project are registered as activated.
type LookupFunc func(root, project string) (bool, error)

// CanonicalPath resolves symlinks and makes p absolute.
func CanonicalPath(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("ruta vacía")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

// DirOf returns the absolute path of dir, resolving symlinks when possible.
func DirOf(dir string) string {
	if strings.TrimSpace(dir) == "" {
		if cwd, err := os.Getwd(); err == nil {
			dir = cwd
		}
	}
	if c, err := CanonicalPath(dir); err == nil {
		return c
	}
	abs, _ := filepath.Abs(dir)
	return abs
}

// FindConfigRoot walks up from startDir looking for .mempfz/config.json and
// stops at the git root or $HOME (inclusive). It does not open the database.
func FindConfigRoot(startDir string) (root string, configPath string, found bool) {
	dir := DirOf(startDir)
	home := ""
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if c, err := CanonicalPath(h); err == nil {
			home = c
		} else {
			home = h
		}
	}
	for {
		candidate := filepath.Join(dir, DirName, ConfigName)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return dir, candidate, true
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return "", "", false
		}
		if home != "" && dir == home {
			return "", "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

// ResolveWithLookup resolves activation state using a registry lookup.
func ResolveWithLookup(startDir string, lookup LookupFunc) (Resolution, error) {
	dir := DirOf(startDir)
	root, configPath, found := FindConfigRoot(dir)
	if !found {
		return Resolution{State: StateInactive, Dir: dir}, nil
	}
	rootCanon, err := CanonicalPath(root)
	if err != nil {
		rootCanon = root
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return Resolution{State: StateCloned, Dir: dir, Root: rootCanon}, &ConfigError{Code: CodeConfigParse, Message: err.Error()}
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return Resolution{State: StateCloned, Dir: dir, Root: rootCanon}, err
	}
	if lookup == nil {
		return Resolution{State: StateCloned, Dir: dir, Root: rootCanon, Config: cfg, Project: cfg.Project}, nil
	}
	active, err := lookup(rootCanon, cfg.Project)
	if err != nil {
		return Resolution{}, err
	}
	state := StateCloned
	if active {
		state = StateActive
	}
	return Resolution{State: state, Dir: dir, Root: rootCanon, Config: cfg, Project: cfg.Project}, nil
}

// CachePath returns ~/.mempfz/activations.cache under dataDir.
func CachePath(dataDir string) string {
	return filepath.Join(dataDir, CacheName)
}

// WriteCache writes activations.cache atomically (read-only copy for hooks).
func WriteCache(dataDir string, activations []Activation) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if activations == nil {
		activations = []Activation{}
	}
	data, err := json.MarshalIndent(activations, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWrite(CachePath(dataDir), data, 0o600)
}

// ReadCache reads activations.cache. A missing file yields an empty slice.
func ReadCache(dataDir string) ([]Activation, error) {
	data, err := os.ReadFile(CachePath(dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Activation
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ResolveFast resolves activation state using only the filesystem and
// activations.cache (never opens SQLite).
func ResolveFast(startDir, dataDir string) (Resolution, error) {
	dir := DirOf(startDir)
	root, configPath, found := FindConfigRoot(dir)
	if !found {
		return Resolution{State: StateInactive, Dir: dir}, nil
	}
	rootCanon, err := CanonicalPath(root)
	if err != nil {
		rootCanon = root
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return Resolution{State: StateCloned, Dir: dir, Root: rootCanon}, nil
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return Resolution{State: StateCloned, Dir: dir, Root: rootCanon}, err
	}
	if dataDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dataDir = filepath.Join(home, DirName)
		}
	}
	cache, err := ReadCache(dataDir)
	if err != nil {
		return Resolution{}, err
	}
	state := StateCloned
	for _, a := range cache {
		if a.Project != cfg.Project {
			continue
		}
		if c, err := CanonicalPath(a.RootPath); err == nil && c == rootCanon {
			state = StateActive
			break
		}
		if a.RootPath == rootCanon {
			state = StateActive
			break
		}
	}
	return Resolution{State: state, Dir: dir, Root: rootCanon, Config: cfg, Project: cfg.Project}, nil
}

// NotActiveMessage is the MCP G3 message for a non-active directory.
func NotActiveMessage(dir string) string {
	return fmt.Sprintf("MemPFZ no está activo en `%s`. No se guardó nada. Para activarlo, ejecuta `mempfz init` en la raíz del proyecto.", dir)
}

// ClonedNotice is the one-per-session notice for a CLONED project.
func ClonedNotice() string {
	return "Este proyecto usa MemPFZ. Ejecuta `mempfz init` para activarlo."
}
