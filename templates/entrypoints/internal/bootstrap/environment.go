// Package bootstrap provides the shared building blocks of the container
// entrypoints: process environment handling, Zabbix configuration file
// updates, logging and the final hand-off to the service binary.
package bootstrap

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Environment is a mutable set of environment variables keyed by name.
// The entrypoint modifies it while preparing a service and passes the
// result to the final process.
type Environment map[string]string

// NewEnvironment parses "NAME=value" pairs as returned by os.Environ.
func NewEnvironment(values []string) Environment {
	env := make(Environment, len(values))
	for _, item := range values {
		name, value, found := strings.Cut(item, "=")
		if found {
			env[name] = value
		}
	}
	return env
}

// List returns the variables as sorted "NAME=value" pairs suitable for exec.
func (env Environment) List() []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)

	values := make([]string, 0, len(names))
	for _, name := range names {
		values = append(values, name+"="+env[name])
	}
	return values
}

// ValueOrDefault returns the value of name, or defaultValue when the
// variable is not present. An empty value counts as present; use
// ValueOrDefaultNonEmpty to treat it as missing.
func (env Environment) ValueOrDefault(name, defaultValue string) string {
	value, found := env[name]
	if !found {
		return defaultValue
	}
	return value
}

// SetDefault stores defaultValue unless the variable is already present.
func (env Environment) SetDefault(name, defaultValue string) {
	if _, found := env[name]; !found {
		env[name] = defaultValue
	}
}

// SetDefaultNonEmpty stores defaultValue unless the variable already has a
// non-empty value.
func (env Environment) SetDefaultNonEmpty(name, defaultValue string) {
	if env[name] == "" {
		env[name] = defaultValue
	}
}

// ValueOrDefaultNonEmpty returns the value of name, or defaultValue when
// the variable is missing or empty.
func (env Environment) ValueOrDefaultNonEmpty(name, defaultValue string) string {
	if value := env[name]; value != "" {
		return value
	}
	return defaultValue
}

// Enabled reports whether the variable is set to 1, true, yes or on.
func (env Environment) Enabled(name string) bool {
	switch strings.ToLower(strings.TrimSpace(env[name])) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// RequiredHomeDir returns the Zabbix home directory,
// verifying that it exists.
func RequiredHomeDir(env Environment) (string, error) {
	return requiredDir(env, "ZABBIX_USER_HOME_DIR")
}

// RequiredConfigDir returns the Zabbix config directory,
// verifying that it exists.
func RequiredConfigDir(env Environment) (string, error) {
	return requiredDir(env, "ZABBIX_CONF_DIR")
}

func requiredDir(env Environment, name string) (string, error) {
	dir := env[name]
	if err := validateDir(dir); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return dir, nil
}

// CommonDirs returns the Zabbix home and config directories
// (ZABBIX_USER_HOME_DIR and ZABBIX_CONF_DIR), verifying that both exist.
func CommonDirs(env Environment) (homeDir, configDir string, err error) {
	homeDir, err = RequiredHomeDir(env)
	if err != nil {
		return "", "", err
	}

	configDir, err = RequiredConfigDir(env)
	if err != nil {
		return "", "", err
	}

	return homeDir, configDir, nil
}

// validateDir verifies that dir is an existing directory.
func validateDir(dir string) error {
	if dir == "" {
		return errors.New("must be set")
	}

	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("access %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", dir)
	}

	return nil
}

// ClearPrivateEnv removes configuration variables that the service
// should not inherit, by default everything with the ZABBIX_, DB_, MYSQL_
// and POSTGRES_ prefixes. ZBX_CLEAR_ENV=false disables the cleanup.
func ClearPrivateEnv(env Environment, prefixes ...string) {
	if env["ZBX_CLEAR_ENV"] == "false" {
		return
	}

	if len(prefixes) == 0 {
		prefixes = []string{"ZABBIX_", "DB_", "MYSQL_", "POSTGRES_"}
	}
	for name := range env {
		if hasAnyPrefix(name, prefixes) {
			delete(env, name)
		}
	}
}

func hasAnyPrefix(value string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}
