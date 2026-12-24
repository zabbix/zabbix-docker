// Package secrets resolves credentials and TLS files for Zabbix entrypoints.
package secrets

import (
	"path/filepath"
	"runtime"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/storageprovider"
)

// Component identifies an image family in the explicit secret registry.
type Component string

const (
	Agent       Component = "agent"
	Agent2      Component = "agent2"
	ServerMySQL Component = "server-mysql"
	ServerPgSQL Component = "server-pgsql"
	ProxyMySQL  Component = "proxy-mysql"
	ProxySQLite Component = "proxy-sqlite3"
	WebMySQL    Component = "web-mysql"
	WebPgSQL    Component = "web-pgsql"
	WebService  Component = "web-service"
	MCPServer   Component = "mcp-server"
	Bridge      Component = "bridge-adapter"
)

// Command identifies the entrypoint operation whose secrets are needed.
type Command string

const (
	Service       Command = "service"
	InitDB        Command = bootstrap.InitDBCommand
	InitHistory   Command = bootstrap.InitHistoryProvidersCommand
	InitTelemetry Command = bootstrap.InitTelemetryCommand
	AcceptLicense Command = "accept-license"
)

var (
	externalSecretsRoot = platformSecretRoot(false)
	internalSecretsRoot = platformSecretRoot(true)
	dockerSecretsRoot   = platformDockerSecretsRoot()
)

func platformDockerSecretsRoot() string {
	if runtime.GOOS == "windows" {
		return platformSecretRoot(false)
	}
	return "/run/secrets"
}

// WithService resolves service secrets before component preparation.
// Initialization handlers resolve their own narrower secret plans.
func WithService(component Component, binary string, next bootstrap.Entrypoint) bootstrap.Entrypoint {
	return func(env bootstrap.Environment, args []string) error {
		service := len(args) == 0
		if binary != "" {
			_, service = bootstrap.ServiceArgs(args, binary)
		}
		if service {
			if err := Resolve(env, component, Service); err != nil {
				return err
			}
		}
		return next(env, args)
	}
}

// WithDBInit resolves database-initialization secrets before next.
func WithDBInit(component Component, next func(bootstrap.Environment) error) func(bootstrap.Environment) error {
	return func(env bootstrap.Environment) error {
		if err := Resolve(env, component, InitDB); err != nil {
			return err
		}
		return next(env)
	}
}

// WithHistoryInit resolves history-provider initialization secrets before next.
func WithHistoryInit(component Component, next func(bootstrap.Environment) (int, error)) func(bootstrap.Environment) (int, error) {
	return withStorageInit(component, InitHistory, next)
}

// WithTelemetryInit resolves telemetry initialization secrets before next.
func WithTelemetryInit(component Component, next func(bootstrap.Environment) (int, error)) func(bootstrap.Environment) (int, error) {
	return withStorageInit(component, InitTelemetry, next)
}

func withStorageInit(component Component, command Command,
	next func(bootstrap.Environment) (int, error)) func(bootstrap.Environment) (int, error) {
	return func(env bootstrap.Environment) (int, error) {
		if err := Resolve(env, component, command); err != nil {
			return 0, err
		}
		return next(env)
	}
}

func platformSecretRoot(internal bool) string {
	name := "secrets"
	if internal {
		name = "secrets_internal"
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(`C:\zabbix`, name)
	}
	return filepath.Join("/run/zabbix", name)
}

// Resolve applies the explicit registry for one component and command.
// Only service startup clears secrets_internal.
// Empty environment variables are treated as unset. A zero-length secret file,
// however, is an explicitly supplied empty value and is preserved.
func Resolve(env bootstrap.Environment, component Component, command Command) error {
	if isServerOrProxy(component) || isWeb(component) {
		dropProviderSecretSources(env, component)
	}
	p, err := secretPlan(env, component, command)
	if err != nil {
		return err
	}
	managed := &managedSecrets{}
	defer managed.close()
	if command == Service {
		if err := managed.clear(); err != nil {
			return err
		}
	}
	if len(p.files) == 0 && len(p.values) == 0 && len(p.aliases) == 0 {
		return nil
	}
	if isServerOrProxy(component) && (command != InitDB || env["ZBX_VAULTDBPATH"] != "") {
		if err := resolveSharedTLSDirectories(env); err != nil {
			return err
		}
	}

	if err := p.resolve(managed, env); err != nil {
		return err
	}
	return p.prepareTLS(managed, env, component, command)
}

func (p *plan) resolve(managed *managedSecrets, env bootstrap.Environment) error {
	for _, name := range p.history {
		if err := storageprovider.NormalizeHistoryTLS(env, name); err != nil {
			return err
		}
	}
	for _, alias := range p.aliases {
		if err := normalizeSecretAlias(env, alias); err != nil {
			return err
		}
	}

	for _, spec := range p.files {
		if err := resolveFileSecret(managed, env, spec); err != nil {
			return err
		}
	}
	for _, spec := range p.values {
		if err := resolveValueSecret(env, spec); err != nil {
			return err
		}
	}

	return nil
}

func (p *plan) prepareTLS(managed *managedSecrets, env bootstrap.Environment, component Component, command Command) error {
	if (command == InitDB || isWeb(component)) && env["ZBX_VAULTDBPATH"] != "" {
		if err := resolveGlobalCA(managed, env, nil); err != nil {
			return err
		}
	}
	if isWeb(component) && command == Service {
		return resolveWebAPMCA(managed, env)
	}
	if command == InitDB || !isServerOrProxy(component) {
		return nil
	}
	if command == Service {
		if err := prepareVaultTLSFiles(managed, env); err != nil {
			return err
		}
	}
	if err := prepareHistoryProviderTLSFiles(managed, env, p.history, command); err != nil {
		return err
	}
	if err := resolveGlobalCA(managed, env, p.history); err != nil {
		return err
	}
	if p.telemetryCA != nil {
		return resolveTelemetryCA(managed, env, *p.telemetryCA)
	}
	return nil
}
