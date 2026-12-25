// Package web implements the entrypoint flow shared by the web frontend
// images: PHP and web server configuration on top of a prepared database.
package web

import (
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/hooks"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/secrets"
)

// DB abstracts the frontend database backend, implemented by the
// mysql and postgresql packages.
type DB interface {
	Configure(string) error
	Wait() error
	Name() string
	Schema() string
	User() string
	Password() string
}

// DBType selects the database flavour of the frontend image.
type DBType string

const (
	MySQL      DBType = "MYSQL"
	PostgreSQL DBType = "POSTGRESQL"
)

// ServerType selects the web server of the frontend image.
type ServerType string

const (
	Apache ServerType = "apache"
	Nginx  ServerType = "nginx"
)

const dbName = "zabbix"

// Options describes the concrete frontend image flavour.
type Options struct {
	DBType DBType
	Server ServerType
}

// Entrypoint binds a frontend database implementation and image flavour to
// the shared web entrypoint flow.
func Entrypoint[T DB](newDB func(bootstrap.Environment) T, opts Options) bootstrap.Entrypoint {
	return func(env bootstrap.Environment, args []string) error {
		if len(args) != 0 {
			return bootstrap.Execute(args, env)
		}

		component := secrets.WebMySQL
		if opts.DBType == PostgreSQL {
			component = secrets.WebPgSQL
		}
		if err := secrets.Resolve(env, component, secrets.Service); err != nil {
			return err
		}
		return run(env, newDB(env), opts)
	}
}

func run(env bootstrap.Environment, db DB, opts Options) error {
	bootstrap.LogInfo("** Preparing Zabbix web-interface (%s) with %s database",
		serverDisplayName(opts.Server), databaseDisplayName(opts.DBType))

	prepareWebServer := prepareNginx

	env.SetDefaultNonEmpty("ZBX_SERVER_NAME", "Zabbix docker")

	if opts.Server == Apache {
		env.SetDefaultNonEmpty("DAEMON_USER", "apache")
		env.SetDefaultNonEmpty("DAEMON_GROUP", "apache")

		prepareWebServer = prepareApache
	} else {
		env.SetDefaultNonEmpty("DAEMON_USER", "nginx")
		env.SetDefaultNonEmpty("DAEMON_GROUP", "nginx")
	}
	if err := secrets.ChownGenerated(env["DAEMON_USER"]); err != nil {
		return err
	}

	prepareFrontendAliases(env)

	if err := db.Configure(dbName); err != nil {
		return err
	}

	if err := db.Wait(); err != nil {
		return err
	}

	if err := preparePHP(env, opts.DBType); err != nil {
		return err
	}

	if err := prepareWebServer(env); err != nil {
		return err
	}

	setDBEnv(env, db)

	if err := hooks.Run(env); err != nil {
		return err
	}

	clearWebEnv(env)

	return startStack(env, opts.Server)
}

func serverDisplayName(server ServerType) string {
	if server == Apache {
		return "Apache"
	}

	return "Nginx"
}

func databaseDisplayName(database DBType) string {
	if database == PostgreSQL {
		return "PostgreSQL"
	}

	return "MySQL"
}

func setDBEnv(env bootstrap.Environment, db DB) {
	env["DB_SERVER_DBNAME"] = db.Name()
	env["DB_SERVER_SCHEMA"] = db.Schema()
	env["DB_SERVER_USER"] = db.User()
	env["DB_SERVER_PASS"] = db.Password()
}

func clearWebEnv(env bootstrap.Environment) {
	prefixes := []string{"MYSQL_", "POSTGRES_"}

	if env["ZBX_VAULTDBPATH"] != "" {
		prefixes = append(prefixes, "DB_SERVER_USER", "DB_SERVER_PASS")
	}

	bootstrap.ClearPrivateEnv(env, prefixes...)
}
