package main

import (
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/config"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
)

const (
	mcpServerBinary = "/usr/sbin/zabbix_mcp_server"
	toolAccessFile  = "zabbix_mcp_server_tool_access.conf"
)

// runtimeDir must match the Include path in zabbix_mcp_server.conf.
var runtimeDir = "/tmp"

func prepareService(env bootstrap.Environment) error {
	bootstrap.LogInfo("** Preparing Zabbix MCP server")

	_, configDir, err := bootstrap.CommonDirs(env)
	if err != nil {
		return err
	}

	env.SetDefaultNonEmpty("ZBX_ALLOWEDIP", "127.0.0.1,::1")

	if err := config.ConfigureToolAccessRules(env,
		filepath.Join(configDir, toolAccessFile), filepath.Join(runtimeDir, toolAccessFile),
	); err != nil {
		return err
	}

	bootstrap.ClearPrivateEnv(env)

	return nil
}

func main() {
	entry := bootstrap.Service(mcpServerBinary, secrets.WithService(secrets.MCPServer, prepareService))
	bootstrap.Main(entry)
}
