package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
)

const (
	bridgeAdapterBinary      = "/usr/sbin/zabbix_bridge_adapter"
	allowedMethodsConfigFile = "zabbix_bridge_adapter_allowed_methods.conf"
	acceptLicenseCommand     = string(secrets.AcceptLicense)
)

// runtimeDir must match the Include path in zabbix_bridge_adapter.conf.
var runtimeDir = "/tmp"

func licenseCommand(env bootstrap.Environment) ([]string, error) {
	version := strings.TrimSpace(env["ZBX_EULAVERSION"])
	if version == "" {
		return nil, fmt.Errorf("accept-license: set ZBX_EULAVERSION to the reviewed bundled EULA version; no license has been accepted")
	}

	configDir := env.ValueOrDefaultNonEmpty("ZABBIX_CONF_DIR", "/etc/zabbix")
	return []string{
		bridgeAdapterBinary, "-c", filepath.Join(configDir, "zabbix_bridge_adapter.conf"),
		"license", "accept", "--non-interactive", "--version", version,
	}, nil
}

func prepareService(env bootstrap.Environment) error {
	bootstrap.LogInfo("** Preparing Zabbix Bridge Adapter")

	variables, err := bootstrap.CollectIndexed(env, []string{"ZBX_ALLOWEDAPIMETHODS"}, false)
	if err != nil {
		return err
	}
	if len(variables) > 0 {
		configDir, err := bootstrap.RequiredConfigDir(env)
		if err != nil {
			return err
		}
		runtimePath := filepath.Join(runtimeDir, allowedMethodsConfigFile)
		if err := config.CopyTemplate(filepath.Join(configDir, allowedMethodsConfigFile), runtimePath, 0o600); err != nil {
			return err
		}
		if err := config.WriteIndexedParameter(runtimePath, "AllowedAPIMethods", variables); err != nil {
			return err
		}
	}

	bootstrap.ClearPrivateEnv(env)

	return nil
}

func withLicense(service bootstrap.Entrypoint) bootstrap.Entrypoint {
	return func(env bootstrap.Environment, args []string) error {
		if len(args) == 0 || args[0] != acceptLicenseCommand {
			return service(env, args)
		}
		if len(args) != 1 {
			return fmt.Errorf("usage: accept-license (set ZBX_EULAVERSION in the environment)")
		}
		command, err := licenseCommand(env)
		if err != nil {
			return err
		}
		// The adapter validates its TLS configuration before accepting the EULA.
		if err := secrets.Resolve(env, secrets.Bridge, secrets.AcceptLicense); err != nil {
			return err
		}
		bootstrap.LogInfo("** Accepting EULA version %q", strings.TrimSpace(env["ZBX_EULAVERSION"]))
		bootstrap.ClearPrivateEnv(env)
		bootstrap.LogInfo("** Executing: %q", command)
		return bootstrap.Execute(command, env)
	}
}

func main() {
	entry := bootstrap.Service(bridgeAdapterBinary, secrets.WithService(secrets.Bridge, prepareService))
	bootstrap.Main(withLicense(entry))
}
