// Package mempfz implements the product-level project activation gate:
// project config validation, activation state resolution and the local
// activations cache used by hooks.
package mempfz

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

const (
	DirName      = ".mempfz"
	ConfigName   = "config.json"
	ConfigRel    = ".mempfz/config.json"
	CacheName    = "activations.cache"
	DefaultPort  = 7438
	MaxConfigLen = 4 * 1024
)

// Config is the committed project configuration (.mempfz/config.json).
type Config struct {
	Version   int    `json:"version"`
	Server    string `json:"server"`
	Project   string `json:"project"`
	Language  string `json:"language"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
}

const (
	CodeConfigParse    = "E_CONFIG_PARSE"
	CodeConfigVersion  = "E_CONFIG_VERSION"
	CodeConfigServer   = "E_CONFIG_SERVER"
	CodeConfigProject  = "E_CONFIG_PROJECT"
	CodeConfigLanguage = "E_CONFIG_LANGUAGE"
)

// ConfigError carries a stable configuration error code.
type ConfigError struct {
	Code    string
	Message string
}

func (e *ConfigError) Error() string { return e.Code + ": " + e.Message }

func configErr(code, format string, args ...any) error {
	return &ConfigError{Code: code, Message: fmt.Sprintf(format, args...)}
}

var projectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}$`)
var languagePattern = regexp.MustCompile(`^[a-z]{2}$`)

// ParseConfig strictly parses and validates .mempfz/config.json bytes.
func ParseConfig(data []byte) (*Config, error) {
	if len(data) > MaxConfigLen {
		return nil, configErr(CodeConfigParse, "el archivo supera 4 KiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, configErr(CodeConfigParse, "JSON inválido: %v", err)
	}
	if dec.More() {
		return nil, configErr(CodeConfigParse, "contenido extra después del JSON")
	}
	if err := ValidateConfig(&cfg); err != nil {
		return nil, err
	}
	cfg.Server = strings.TrimSpace(cfg.Server)
	cfg.Project = strings.TrimSpace(cfg.Project)
	cfg.Language = strings.TrimSpace(cfg.Language)
	return &cfg, nil
}

// ValidateConfig validates every field rule from SPEC §4.1.
func ValidateConfig(cfg *Config) error {
	if cfg == nil {
		return configErr(CodeConfigParse, "config vacío")
	}
	if cfg.Version != 1 {
		return configErr(CodeConfigVersion, "version debe ser 1")
	}
	if err := ValidateServerURL(cfg.Server); err != nil {
		return configErr(CodeConfigServer, "%v", err)
	}
	if !projectNamePattern.MatchString(strings.TrimSpace(cfg.Project)) {
		return configErr(CodeConfigProject, "project inválido: %q", cfg.Project)
	}
	if !languagePattern.MatchString(strings.TrimSpace(cfg.Language)) {
		return configErr(CodeConfigLanguage, "language debe ser ISO 639-1: %q", cfg.Language)
	}
	return nil
}

// ValidateServerURL requires https, a host, no path, query, fragment or trailing slash.
func ValidateServerURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("server vacío")
	}
	if strings.HasSuffix(raw, "/") {
		return fmt.Errorf("server sin / final")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("URL inválida")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("server debe usar https")
	}
	if u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("server debe ser solo https://host sin path, query ni / final")
	}
	return nil
}

// NormalizeProjectName lowercases and collapses separators for new projects.
func NormalizeProjectName(name string) string {
	n := strings.ToLower(strings.TrimSpace(norm.NFC.String(name)))
	n = strings.ReplaceAll(n, " ", "-")
	n = strings.ReplaceAll(n, "_", "-")
	for strings.Contains(n, "--") {
		n = strings.ReplaceAll(n, "--", "-")
	}
	n = strings.Trim(n, "-._")
	if len(n) > 63 {
		n = n[:63]
	}
	return n
}

// DefaultProjectFromDir derives a candidate project name from a folder name.
func DefaultProjectFromDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return NormalizeProjectName(filepath.Base(abs))
}

// ConfigPath returns the .mempfz/config.json path under root.
func ConfigPath(root string) string {
	return filepath.Join(root, DirName, ConfigName)
}

// WriteConfig writes .mempfz/config.json atomically and creates .mempfz.
func WriteConfig(root string, cfg *Config) error {
	if err := ValidateConfig(cfg); err != nil {
		return err
	}
	dir := filepath.Join(root, DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("crear %s: %w", DirName, err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWrite(filepath.Join(dir, ConfigName), data, 0o644)
}

// ReadmeContent returns the .mempfz/README.md explanation committed with config.
func ReadmeContent(cfg *Config) []byte {
	return []byte(fmt.Sprintf(`# MemPFZ — %s

Este proyecto usa MemPFZ para compartir memoria entre los agentes del equipo.

- Configuración del proyecto: %s (version %d, idioma %s, servidor %s)
- No guardes secretos, contraseñas ni datos personales en las memorias.
- Para activar este proyecto en tu máquina ejecuta: mempfz init
- Lo que se guarda en este proyecto se comparte con el equipo; usa scope: personal para notas que no deben salir de tu máquina.
`, cfg.Project, ConfigRel, cfg.Version, cfg.Language, cfg.Server))
}

// WriteReadme writes .mempfz/README.md atomically.
func WriteReadme(root string, cfg *Config) error {
	dir := filepath.Join(root, DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("crear %s: %w", DirName, err)
	}
	return atomicWrite(filepath.Join(dir, "README.md"), ReadmeContent(cfg), 0o644)
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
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
	ok = true
	return nil
}

// NowRFC3339 returns the current UTC timestamp used in configs and activations.
func NowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}
