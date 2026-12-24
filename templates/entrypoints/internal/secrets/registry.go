package secrets

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

type fileSecretSpec struct {
	inline    string
	file      string
	category  string
	location  string
	legacyDir string
	active    bool
}

type valueSecretSpec struct {
	name     string
	category string
	active   bool
}

type secretAlias struct {
	legacy    string
	canonical string
}

var vaultTLSFileDefinitions = []struct {
	inline, file, location, category string
}{
	{"ZBX_VAULTTLSCERT", "ZBX_VAULTTLSCERTFILE", "ZBX_SSLCERTLOCATION", "ssl/certs"},
	{"ZBX_VAULTTLSKEY", "ZBX_VAULTTLSKEYFILE", "ZBX_SSLKEYLOCATION", "ssl/keys"},
}

const webCerts = "/etc/zabbix/web/certs"

type plan struct {
	files   []fileSecretSpec
	values  []valueSecretSpec
	aliases []secretAlias
}

func secretPlan(env bootstrap.Environment, component Component, command Command) (plan, error) {
	var p plan
	if command == Service {
		p.addServiceTLS(env, component)
	}
	if !isServerOrProxy(component) && !isWeb(component) {
		return p, nil
	}
	if command == Service || command == InitDB {
		p.addDatabase(env, component)
	}
	if command == Service || command == InitDB || command == InitTelemetry {
		p.addVault(env, component)
	}
	if (isServer(component) && command == InitHistory) || (command == Service && !isProxy(component)) {
		if err := p.addProviders(env, component, "history"); err != nil {
			return plan{}, err
		}
	}
	if command == Service || (command == InitTelemetry && !isWeb(component)) {
		if err := p.addProviders(env, component, "telemetry"); err != nil {
			return plan{}, err
		}
	}
	return p, nil
}

func (p *plan) addFiles(category, legacy string, active bool, names ...string) {
	for _, name := range names {
		p.files = append(p.files, fileSecretSpec{inline: name, file: name + "FILE", category: category, legacyDir: legacy, active: active})
	}
}

func (p *plan) addValues(category string, active bool, names ...string) {
	for _, name := range names {
		p.values = append(p.values, valueSecretSpec{name: name, category: category, active: active})
	}
}

func (p *plan) addServiceTLS(env bootstrap.Environment, component Component) {
	enc := filepath.Join(env["ZABBIX_USER_HOME_DIR"], "enc")
	switch component {
	case Agent, Agent2, ProxyMySQL, ProxySQLite:
		p.addFiles("tls", enc, true, "ZBX_TLSCA", "ZBX_TLSCRL", "ZBX_TLSCERT", "ZBX_TLSKEY", "ZBX_TLSPSK")
		if isProxy(component) {
			p.addFiles("apm", "", env.Enabled("ZBX_STARTAPMCOLLECTOR"), "ZBX_APMTLSCA", "ZBX_APMTLSCERT", "ZBX_APMTLSKEY")
		}
	case WebService:
		p.addFiles("tls", enc, tlsAcceptsCert(env["ZBX_TLSACCEPT"]), "ZBX_TLSCA", "ZBX_TLSCERT", "ZBX_TLSKEY")
	case MCPServer:
		p.addFiles("tls", enc, tlsAcceptsCert(env["ZBX_TLSACCEPT"]), "ZBX_TLSCERT", "ZBX_TLSKEY")
	case Bridge:
		listenerMTLS := strings.EqualFold(env["ZBX_TLSMODE"], "mtls")
		listenerTLS := listenerMTLS || strings.EqualFold(env["ZBX_TLSMODE"], "tls")
		apiTLS := strings.EqualFold(env["ZBX_ZABBIXAPITLSCONNECT"], "verify_ca") ||
			strings.EqualFold(env["ZBX_ZABBIXAPITLSCONNECT"], "verify_full")
		p.addFiles("tls", "", listenerMTLS, "ZBX_TLSCA")
		p.addFiles("tls", "", listenerTLS, "ZBX_TLSCERT", "ZBX_TLSKEY")
		p.addFiles("tls", "", apiTLS, "ZBX_ZABBIXAPITLSCA")
	case ServerMySQL, ServerPgSQL:
		p.addFiles("tls", enc, true, "ZBX_TLSCA", "ZBX_TLSCRL", "ZBX_TLSCERT", "ZBX_TLSKEY")
	case WebMySQL, WebPgSQL:
		p.addFiles("tls", enc, env.Enabled("ZBX_SERVER_TLS_ACTIVE"), "ZBX_SERVER_TLS_CA", "ZBX_SERVER_TLS_CERT", "ZBX_SERVER_TLS_KEY")
		p.addFiles("sso", webCerts, true, "ZBX_SSO_SP_KEY", "ZBX_SSO_SP_CERT", "ZBX_SSO_IDP_CERT")
		p.addFiles("apm", "", true, "ZBX_APM_CA")
		p.aliases = append(p.aliases,
			secretAlias{legacy: "ZBX_DB_CA_FILE", canonical: "ZBX_DBTLSCAFILE"},
			secretAlias{legacy: "ZBX_DB_CERT_FILE", canonical: "ZBX_DBTLSCERTFILE"},
			secretAlias{legacy: "ZBX_DB_KEY_FILE", canonical: "ZBX_DBTLSKEYFILE"},
		)
	}
}

func (p *plan) addDatabase(env bootstrap.Environment, component Component) {
	if component == ProxySQLite {
		return
	}
	tls := env["ZBX_DBTLSCONNECT"] != ""
	if isWeb(component) {
		tls = env.Enabled("ZBX_DB_ENCRYPTION")
	}
	p.addFiles("database", "", tls, "ZBX_DBTLSCA", "ZBX_DBTLSCERT", "ZBX_DBTLSKEY")
	local := env["ZBX_VAULTDBPATH"] == ""
	switch component {
	case ServerMySQL, ProxyMySQL, WebMySQL:
		p.addValues("database", local, "MYSQL_USER", "MYSQL_PASSWORD")
		p.addValues("database", true, "MYSQL_ROOT_USER", "MYSQL_ROOT_PASSWORD")
	case ServerPgSQL, WebPgSQL:
		p.addValues("database", local, "POSTGRES_USER", "POSTGRES_PASSWORD")
	}
}

func (p *plan) addVault(env bootstrap.Environment, component Component) {
	active := env["ZBX_VAULT"] != ""
	for _, file := range vaultTLSFileDefinitions {
		spec := fileSecretSpec{inline: file.inline, file: file.file, active: active}
		if isWeb(component) {
			spec.category, spec.legacyDir = "vault", webCerts
		} else {
			spec.category, spec.location = file.category, file.location
			spec.legacyDir = filepath.Join(env["ZABBIX_USER_HOME_DIR"], "enc")
		}
		p.files = append(p.files, spec)
	}
	p.addValues("vault", active, "VAULT_TOKEN", "ZBX_VAULTAPPROLEID", "ZBX_VAULTAPPSECRETID")
	p.aliases = append(p.aliases,
		secretAlias{legacy: "ZBX_VAULTCERTFILE", canonical: "ZBX_VAULTTLSCERTFILE"},
		secretAlias{legacy: "ZBX_VAULTKEYFILE", canonical: "ZBX_VAULTTLSKEYFILE"},
	)
}

func dropProviderSecretSources(env bootstrap.Environment, prefix string, suffixes []string) {
	for name := range env {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if hasProviderSecretSuffix(name, suffixes) {
			delete(env, name)
		}
	}
}

func hasProviderSecretSuffix(name string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func tlsAcceptsCert(modes string) bool {
	for mode := range strings.SplitSeq(modes, ",") {
		if strings.EqualFold(strings.TrimSpace(mode), "cert") {
			return true
		}
	}
	return false
}

func (p *plan) addProviders(env bootstrap.Environment, component Component, family string) error {
	prefix := "ZBX_" + strings.ToUpper(family) + "PROVIDER_"
	includeFiles := family != "history" || isServer(component)
	indices := make(map[string]struct{})
	for name := range env {
		rest, found := strings.CutPrefix(name, prefix)
		if !found || hasProviderSecretSuffix(name, providerLocationSuffixes) {
			continue
		}
		if !includeFiles && hasProviderSecretSuffix(name, providerFileSecretSuffixes) {
			continue
		}
		index, _, _ := strings.Cut(rest, "_")
		if index == "" {
			continue
		}
		if _, valid := bootstrap.ParseIndexedNumber(index); !valid {
			return fmt.Errorf("invalid indexed variable %s", name)
		}
		indices[index] = struct{}{}
	}
	for _, index := range slices.Sorted(maps.Keys(indices)) {
		base := prefix + index
		category := "providers/" + family + "-" + index
		active := env[base] != ""
		if !active {
			if source := configuredProviderSecretSource(env, base, includeFiles); source != "" {
				return fmt.Errorf("%s requires a matching non-empty provider variable %s", source, base)
			}
		}
		for _, secret := range providerSecretDefinitions {
			name := base + secret.Suffix
			if secret.Kind == ProviderValue {
				p.addValues(category, active, name)
			} else if includeFiles {
				p.addFiles(category, "", active, name)
			}
		}
	}
	return nil
}

func isServerOrProxy(component Component) bool {
	return isServer(component) || isProxy(component)
}

func isServer(component Component) bool {
	return component == ServerMySQL || component == ServerPgSQL
}

func isProxy(component Component) bool {
	return component == ProxyMySQL || component == ProxySQLite
}

func isWeb(component Component) bool {
	return component == WebMySQL || component == WebPgSQL
}
