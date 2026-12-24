package main

import (
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/mysql"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/web"
)

func main() {
	entry := web.Entrypoint(mysql.NewForFrontend, web.Options{DBType: web.MySQL, Server: web.Apache})
	bootstrap.Main(secrets.WithService(secrets.WebMySQL, "", entry))
}
