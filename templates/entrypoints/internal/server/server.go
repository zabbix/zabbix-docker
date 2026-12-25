// Package server prepares the runtime environment for Zabbix server.
package server

import (
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/hooks"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/storageinit"
)

// Prepare configures modules, storage providers, HA node settings and hooks.
func Prepare(env bootstrap.Environment) error {
	if env["ZBX_EXPORTFILESIZE"] == "" {
		delete(env, "ZBX_EXPORTDIR")
	}

	if strings.EqualFold(env["ZBX_ENABLE_SNMP_TRAPS"], "true") {
		env["ZBX_STARTSNMPTRAPPER"] = "1"
	}
	delete(env, "ZBX_ENABLE_SNMP_TRAPS")

	_, configDir, err := bootstrap.CommonDirs(env)
	if err != nil {
		return err
	}

	if err := config.MergeParameterValues(filepath.Join(configDir, "zabbix_server_modules.conf"), "LoadModule", env["ZBX_LOADMODULE"]); err != nil {
		return err
	}
	history, err := configureJSONHistoryProviders(env)
	if err != nil {
		return err
	}
	telemetry, err := storageinit.ConfigureTelemetry(env)
	if err != nil {
		return err
	}

	if err := config.WriteIndexedParameter(filepath.Join(configDir, "zabbix_server_history_storage.conf"), "HistoryProvider", history); err != nil {
		return err
	}
	if err := config.WriteIndexedParameter(filepath.Join(configDir, "zabbix_server_telemetry.conf"), "TelemetryProvider", telemetry); err != nil {
		return err
	}

	if err := configureHANode(env); err != nil {
		return err
	}

	bootstrap.ConfigureRunUser(env)

	if err := hooks.Run(env); err != nil {
		return err
	}
	if err := secrets.SetVaultTLSFileNames(env); err != nil {
		return err
	}

	bootstrap.ClearPrivateEnv(env)

	return nil
}

// configureHANode fills ZBX_HANODENAME and ZBX_NODEADDRESS from the host
// name when the corresponding ZBX_AUTO* variable requests it.
func configureHANode(env bootstrap.Environment) error {
	nameMode := env["ZBX_AUTOHANODENAME"]
	var hostname string
	var err error
	if env["ZBX_HANODENAME"] == "" {
		hostname, err = autoHostname(nameMode)
		if err != nil {
			return err
		}
		if hostname != "" {
			env["ZBX_HANODENAME"] = hostname
		}
	}
	delete(env, "ZBX_AUTOHANODENAME")

	if env["ZBX_NODEADDRESS"] == "" {
		if mode := env["ZBX_AUTONODEADDRESS"]; hostname == "" || mode != nameMode {
			hostname, err = autoHostname(mode)
			if err != nil {
				return err
			}
		}
		if hostname != "" {
			env["ZBX_NODEADDRESS"] = hostname + ":" + env.ValueOrDefaultNonEmpty("ZBX_NODEADDRESSPORT", "10051")
		}
	}
	delete(env, "ZBX_AUTONODEADDRESS")

	return nil
}

func autoHostname(mode string) (string, error) {
	if mode != "fqdn" && mode != "hostname" {
		return "", nil
	}
	return bootstrap.Hostname(mode == "fqdn")
}
