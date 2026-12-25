package main

import (
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/hooks"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
)

func prepareService(env bootstrap.Environment) error {
	bootstrap.LogInfo("** Preparing Zabbix agent")

	_, configDir, err := bootstrap.CommonDirs(env)
	if err != nil {
		return err
	}

	config.ConfigureServers(env)

	if err := config.ConfigureItemKeyRules(env, configDir, "zabbix_agentd_item_keys.conf"); err != nil {
		return err
	}

	if err := config.UpdateIndexedParameter(env, filepath.Join(configDir, "zabbix_agentd_aliases.conf"), "Alias", "ZBX_ALIAS"); err != nil {
		return err
	}

	if err := config.UpdateIndexedParameter(env, filepath.Join(configDir, "zabbix_agentd_user_parameters.conf"), "UserParameter", "ZBX_USERPARAMETER"); err != nil {
		return err
	}

	if err := config.ConfigurePerformanceCounters(env, configDir, "zabbix_agentd_perf_counters.conf"); err != nil {
		return err
	}

	if err := configureLoadModules(env, configDir); err != nil {
		return err
	}

	bootstrap.ConfigureRunUser(env)

	if err := hooks.Run(env); err != nil {
		return err
	}

	bootstrap.ClearPrivateEnv(env, "ZABBIX_")

	return nil
}

func main() {
	entry := bootstrap.Service(agentBinary, secrets.WithService(secrets.Agent, prepareService))
	bootstrap.Main(entry)
}
