package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
)

const (
	bridgeAdapterBinary      = "/usr/sbin/zabbix_bridge_adapter"
	allowedMethodsConfigFile = "zabbix_bridge_adapter_allowed_methods.conf"
	acceptLicenseCommand     = "accept-license"
)

func prepareLicenseAcceptance(env bootstrap.Environment) ([]string, error) {
	version := strings.TrimSpace(env["ZBX_EULAVERSION"])
	if version == "" {
		return nil, fmt.Errorf("accept-license: set ZBX_EULAVERSION to the reviewed bundled EULA version; no license has been accepted")
	}

	// The Adapter validates its configuration before accepting the EULA.
	if err := bootstrap.ResolveSecrets(env, bootstrap.SecretsBridge, bootstrap.SecretsService); err != nil {
		return nil, err
	}

	configDir := env.ValueOrDefaultNonEmpty("ZABBIX_CONF_DIR", "/etc/zabbix")
	command := []string{
		bridgeAdapterBinary, "-c", filepath.Join(configDir, "zabbix_bridge_adapter.conf"),
		"license", "accept", "--non-interactive", "--version", version,
	}
	bootstrap.ClearPrivateEnv(env)
	bootstrap.LogInfo("** Accepting EULA version %q", version)
	bootstrap.LogInfo("** Executing: %q", command)

	return command, nil
}

func prepareService(env bootstrap.Environment, runtimePath string) error {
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

func entrypoint(env bootstrap.Environment, args []string) error {
	if len(args) > 0 && args[0] == acceptLicenseCommand {
		if len(args) != 1 {
			return fmt.Errorf("usage: accept-license (set ZBX_EULAVERSION in the environment)")
		}
		command, err := prepareLicenseAcceptance(env)
		if err != nil {
			return err
		}
		return bootstrap.Execute(command, env)
	}

	service := bootstrap.Service(bridgeAdapterBinary, func(env bootstrap.Environment) error {
		return prepareService(env, "/tmp/"+allowedMethodsConfigFile)
	})
	return service(env, args)
}

func main() {
	bootstrap.Main(bootstrap.WithResolvedSecrets(bootstrap.SecretsBridge, bridgeAdapterBinary, entrypoint))
}
