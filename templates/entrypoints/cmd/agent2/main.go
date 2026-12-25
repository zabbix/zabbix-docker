package main

import (
	"os/exec"
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/hooks"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
)

func prepareService(env bootstrap.Environment) error {
	bootstrap.LogInfo("** Preparing Zabbix agent 2")

	homeDir, configDir, err := bootstrap.CommonDirs(env)
	if err != nil {
		return err
	}

	config.ConfigureServers(env)
	configureFeatureSwitches(env)

	if err := config.ConfigureItemKeyRules(env, configDir, "zabbix_agent2_item_keys.conf"); err != nil {
		return err
	}

	if err := config.UpdateIndexedParameter(env, filepath.Join(configDir, "zabbix_agent2_aliases.conf"), "Alias", "ZBX_ALIAS"); err != nil {
		return err
	}

	if err := config.UpdateIndexedParameter(env, filepath.Join(configDir, "zabbix_agent2_user_parameters.conf"), "UserParameter", "ZBX_USERPARAMETER"); err != nil {
		return err
	}

	if err := config.ConfigurePerformanceCounters(env, configDir, "zabbix_agent2_perf_counters.conf"); err != nil {
		return err
	}

	if err := updatePluginConfig(homeDir, configDir); err != nil {
		return err
	}

	if err := hooks.Run(env); err != nil {
		return err
	}

	bootstrap.ClearPrivateEnv(env, "ZABBIX_")

	return nil
}

// configureFeatureSwitches normalizes Agent 2-specific persistent buffer and
// status listener settings.
func configureFeatureSwitches(env bootstrap.Environment) {
	if env["ZBX_ENABLEPERSISTENTBUFFER"] == "true" {
		env["ZBX_ENABLEPERSISTENTBUFFER"] = "1"
	} else {
		delete(env, "ZBX_ENABLEPERSISTENTBUFFER")
		delete(env, "ZBX_PERSISTENTBUFFERFILE")
	}

	if env["ZBX_ENABLESTATUSPORT"] == "true" {
		env.SetDefaultNonEmpty("ZBX_STATUSPORT", "31999")
	} else {
		delete(env, "ZBX_STATUSPORT")
	}
}

// updatePluginConfig writes platform-specific executable paths for Agent 2
// external plugins.
func updatePluginConfig(homeDir, configDir string) error {
	bootstrap.LogInfo("** Preparing Zabbix agent 2 plugin configuration files")

	configDir = filepath.Join(configDir, "zabbix_agent2.d", "plugins.d")
	binDir := pluginBinDir(homeDir)

	type pluginConfig struct {
		file, param, binary string
	}
	plugins := []pluginConfig{
		{"mongodb.conf", "Plugins.MongoDB.System.Path", "mongodb"},
		{"postgresql.conf", "Plugins.PostgreSQL.System.Path", "postgresql"},
		{"mssql.conf", "Plugins.MSSQL.System.Path", "mssql"},
		{"ember.conf", "Plugins.EmberPlus.System.Path", "ember-plus"},
		{"ceph.conf", "Plugins.Ceph.System.Path", "ceph"},
	}

	if _, err := exec.LookPath(nvidiaCommand); err == nil {
		plugins = append(plugins, pluginConfig{"nvidia.conf", "Plugins.NVIDIA.System.Path", "nvidia-gpu"})
	}

	for _, plugin := range plugins {
		if err := config.SetParameter(
			filepath.Join(configDir, plugin.file),
			plugin.param,
			filepath.Join(binDir, plugin.binary+pluginExecSuffix),
		); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	entry := bootstrap.Service(agent2Binary, secrets.WithService(secrets.Agent2, prepareService))
	bootstrap.Main(entry)
}
