package storageprovider

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

const historyPrefix = "ZBX_HISTORYPROVIDER"

var clickHouseHistory = providerDefinition{
	valueTypes: true,
	files:      tlsFiles,
	web:        []string{"provider", "types", "url", "db", "username", "password"},
	secrets:    true,
}

// History describes the server HistoryProvider parameter and the frontend
// history providers. The frontend also accepts one unindexed JSON array.
var History = &Parameter{
	Prefix:        historyPrefix,
	Plural:        "ZBX_HISTORYPROVIDERS",
	pluralInput:   true,
	providerError: "provider must be clickhouse, elasticsearch or sql",
	reserved: map[string]string{
		"value_types": "use types instead of value_types",
		"vault_path":  "vault_path is only supported by telemetry providers",
	},
	providers: map[string]providerDefinition{
		"clickhouse": clickHouseHistory,
		"elasticsearch": {
			valueTypes: true,
			web:        []string{"provider", "types", "url"},
		},
		"sql": {valueTypes: true},
	},
}

// NormalizeHistoryTLS routes deprecated absolute paths through the same shared
// directories as *FILE inputs.
func NormalizeHistoryTLS(env bootstrap.Environment, name string) error {
	hasCA := env[name+"_SSL_CA"] != "" || env[name+"_SSL_CAFILE"] != ""
	raw := env[name]
	if !hasCA && !looksLikeJSONObject(raw) {
		return nil
	}
	fields, err := decodeObject(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	provider, _ := fields["provider"].(string)
	current := History.providers[provider]
	if hasCA && !current.secrets {
		return fmt.Errorf("%s credentials are only supported by ClickHouse providers", name)
	}
	changed := false
	for _, field := range current.files {
		path, _ := fields[field].(string)
		if !filepath.IsAbs(path) {
			continue
		}
		variable, err := legacyTLSVariable(name, field, path)
		if err != nil {
			return err
		}
		if env[variable] != "" {
			return fmt.Errorf("%s: %s cannot be combined with %s", name, field, variable)
		}
		env[variable] = path
		delete(fields, field)
		changed = true
	}
	if !changed {
		return nil
	}
	updated, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	env[name] = string(updated)
	return nil
}
