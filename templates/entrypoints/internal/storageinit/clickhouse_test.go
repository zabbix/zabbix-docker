package storageinit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestProviderCredentials(t *testing.T) {
	queries := make(map[string][]string)
	env := bootstrap.Environment{}
	for _, spec := range []struct{ name, db, types string }{
		{"ZBX_HISTORYPROVIDER_0", "numbers", `,"types":["uint","dbl"]`},
		{"ZBX_HISTORYPROVIDER_1", "logs", `,"types":["log"]`},
		{"ZBX_TELEMETRYPROVIDER_0", "telemetry", ""},
	} {
		env[spec.name] = fmt.Sprintf(`{"provider":"clickhouse","url":%q,"db":%q%s}`, credentialEndpoint(t, queries, spec.db), spec.db, spec.types)
		env[spec.name+"_USERNAME"] = spec.db
		env[spec.name+"_PASSWORD"] = "file-secret"
		env[spec.name+"_SCHEMA"] = `{"create":false}`
	}
	logs := testutil.CaptureStdout(t, func() {
		if _, err := ConfigureHistory(env); err != nil {
			t.Fatal(err)
		}
		if _, err := ConfigureTelemetry(env); err != nil {
			t.Fatal(err)
		}
	})
	checkCheckOnlyQueries(t, queries, map[string]int{"numbers": 3, "logs": 2, "telemetry": 7})
	for _, name := range []string{"ZBX_HISTORYPROVIDER_0", "ZBX_HISTORYPROVIDER_1", "ZBX_TELEMETRYPROVIDER_0"} {
		if !strings.Contains(env[name], `password="file-secret"`) {
			t.Errorf("%s does not contain the resolved password", name)
		}
	}
	if strings.Contains(logs, "file-secret") {
		t.Error("logs contain the password")
	}
	checkNoSchemaOptions(t, env)
}

// credentialEndpoint records queries by label and expects label/file-secret credentials.
func credentialEndpoint(t *testing.T, queries map[string][]string, label string) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		queries[label] = append(queries[label], string(body))
		user, pass, _ := r.BasicAuth()
		if user != label || pass != "file-secret" {
			t.Errorf("incorrect credentials for %s", label)
		}
		fmt.Fprintln(w, "1")
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func checkCheckOnlyQueries(t *testing.T, queries map[string][]string, counts map[string]int) {
	t.Helper()
	for label, count := range counts {
		if len(queries[label]) != count {
			t.Fatalf("%s requests: %v", label, queries[label])
		}
		for _, q := range queries[label] {
			if !strings.Contains(q, "'"+label+"'") {
				t.Errorf("wrong database for %s: %s", label, q)
			}
			if strings.HasPrefix(q, "CREATE") {
				t.Fatalf("check-only request wrote DDL: %s", q)
			}
		}
	}
}

func checkNoSchemaOptions(t *testing.T, env bootstrap.Environment) {
	t.Helper()
	for name, value := range env {
		if strings.HasSuffix(name, "_SCHEMA") {
			t.Errorf("variable was not removed: %s", name)
		}
		if strings.Contains(value, "create=") || strings.Contains(value, "cluster=") {
			t.Error("native configuration contains _SCHEMA options")
		}
	}
}

func TestSchemaOptions(t *testing.T) {
	base := bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": `{"provider":"clickhouse","url":"http://unused:8123","db":"data","types":["uint"]}`}
	for _, raw := range []string{`{}`, `null`, `{"create":"true"}`, `{"create":true,"clustr":"x"}`, `{"create":true,"ttl":-1}`, `{"create":true,"partition":"unsupported"}`, `{"create":false} {}`} {
		t.Run(raw, func(t *testing.T) {
			env := maps.Clone(base)
			env["ZBX_HISTORYPROVIDER_0_SCHEMA"] = raw
			prepareCADirs(t, env)
			if _, err := PrepareHistory(env); err == nil {
				t.Fatal("invalid options accepted")
			}
		})
	}
	for name, value := range map[string]string{
		"native":           `clickhouse;url=http://unused:8123,db=data,value_types="uint"`,
		"other provider":   `{"provider":"unknown","url":"http://unused:9200","types":["uint"]}`,
		"missing database": `{"provider":"clickhouse","url":"http://unused:8123","types":["uint"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			env := bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": value, "ZBX_HISTORYPROVIDER_0_SCHEMA": `{"create":true}`}
			prepareCADirs(t, env)
			if _, err := PrepareHistory(env); err == nil {
				t.Fatal("invalid provider accepted")
			}
		})
	}
}

func TestNoSchemaNoConnection(t *testing.T) {
	env := bootstrap.Environment{"ZBX_TELEMETRYPROVIDER_0": `{"provider":"clickhouse","url":"http://unused:8123","db":"data"}`}
	if count, err := PrepareTelemetry(env); err != nil || count != 0 {
		t.Fatalf("prepared %d providers without _SCHEMA: %v", count, err)
	}
}

func TestSchemaVaultCredentials(t *testing.T) {
	chCalls, vaultCalls := 0, 0
	clickhouse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chCalls++
		username, password, ok := r.BasicAuth()
		if !ok || username != "vault-user" || password != "vault-secret" {
			t.Error("Vault credentials not used")
		}
		fmt.Fprintln(w, "1")
	}))
	defer clickhouse.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vaultCalls++
		if r.URL.Path != "/v1/secret/data/telemetry" || r.Header.Get("X-Vault-Token") != "test-token" {
			t.Errorf("unexpected Vault request: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"data":{"data":{"username":"vault-user","password":"vault-secret"}}}`)
	}))
	defer server.Close()
	env := bootstrap.Environment{
		"ZBX_VAULT": "HashiCorp", "ZBX_VAULTURL": server.URL, "VAULT_TOKEN": "test-token",
		"ZBX_TELEMETRYPROVIDER_0": fmt.Sprintf(`{"provider":"clickhouse","url":%q,"db":"telemetry","vault_path":"secret/telemetry"}`, clickhouse.URL),
	}
	env["ZBX_TELEMETRYPROVIDER_0_SCHEMA"] = `{"create":false}`
	if _, err := ConfigureTelemetry(env); err != nil {
		t.Fatal(err)
	}
	if vaultCalls != 1 || chCalls == 0 {
		t.Fatalf("Vault requests=%d, ClickHouse requests=%d", vaultCalls, chCalls)
	}
	if strings.Contains(env["ZBX_TELEMETRYPROVIDER_0"], "vault-secret") || env["ZBX_VAULTDBPATH"] != "" {
		t.Fatal("schema initialization mutated the service's Vault configuration")
	}

	env["ZBX_HISTORYPROVIDER_0"] = fmt.Sprintf(`{"provider":"clickhouse","url":%q,"db":"history","types":["uint"],"username":"vault-user","password":"vault-secret"}`, clickhouse.URL)
	env["ZBX_HISTORYPROVIDER_0_SCHEMA"] = `{"create":false}`
	chCalls = 0
	if _, err := ConfigureHistory(env); err != nil {
		t.Fatal(err)
	}
	if vaultCalls != 1 || chCalls == 0 {
		t.Fatalf("history preparation: Vault requests=%d, ClickHouse requests=%d", vaultCalls-1, chCalls)
	}
}

func TestInvalidConnectionFields(t *testing.T) {
	for _, field := range []string{"url", "db", "username", "password", "source_ip", "ssl_key_password", "vault_path"} {
		t.Run(field, func(t *testing.T) {
			fields := map[string]any{"provider": "clickhouse", "url": "http://unused:8123", "db": "data"}
			fields[field] = map[string]any{}
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			env := bootstrap.Environment{
				"ZBX_TELEMETRYPROVIDER_0":        string(raw),
				"ZBX_TELEMETRYPROVIDER_0_SCHEMA": `{"create":true}`,
			}
			prepareCADirs(t, env)
			_, err = PrepareTelemetry(env)
			if err == nil || !strings.Contains(err.Error(), field+" must") ||
				!strings.Contains(err.Error(), "ZBX_TELEMETRYPROVIDER_0") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestMixedProviderFormats(t *testing.T) {
	native := `clickhouse;url=http://unused:8123,db=data,value_types="uint"`
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":          native,
		"ZBX_HISTORYPROVIDER_1":          `{"provider":"clickhouse","url":"http://unused:8123","db":"data","types":["log"]}`,
		"ZBX_HISTORYPROVIDER_1_PASSWORD": "secret",
	}
	if _, err := ConfigureHistory(env); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_HISTORYPROVIDER_0"] != native {
		t.Error("native configuration changed")
	}
	if !strings.HasPrefix(env["ZBX_HISTORYPROVIDER_1"], "clickhouse;") || !strings.Contains(env["ZBX_HISTORYPROVIDER_1"], `password="secret"`) {
		t.Error("JSON provider was not converted")
	}
	if _, exists := env["ZBX_HISTORYPROVIDER_1_PASSWORD"]; exists {
		t.Error("password variable was not removed")
	}
}

func TestInitSkipsProviderWithoutSchema(t *testing.T) {
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":          `{"provider":"unknown"}`,
		"ZBX_HISTORYPROVIDER_0_PASSWORD": "secret",
	}
	if count, err := PrepareHistory(env); err != nil || count != 0 {
		t.Fatalf("prepared %d providers without _SCHEMA: %v", count, err)
	}
	if env["ZBX_HISTORYPROVIDER_0_PASSWORD"] != "secret" {
		t.Error("init changed credentials for a provider without _SCHEMA")
	}
}

func TestValidateAllProvidersBeforeRequests(t *testing.T) {
	for _, test := range []struct {
		name, provider, options string
		env                     map[string]string
	}{
		{"ClickHouse options", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["uint"]}`, `{}`, nil},
		{"Elasticsearch options", `{"provider":"elasticsearch","url":"http://unused:9200","types":["uint"]}`, `{}`, nil},
		{"ClickHouse URL", `{"provider":"clickhouse","url":"invalid","db":"history","types":["uint"]}`, `{"create":true}`, nil},
		{"Elasticsearch URL", `{"provider":"elasticsearch","url":"invalid","types":["uint"]}`, `{"create":true}`, nil},
		{"ClickHouse CA directory", `{"provider":"clickhouse","url":"https://unused:8123","db":"history","types":["uint"]}`, `{"create":true}`, nil},
		{"ClickHouse missing types", `{"provider":"clickhouse","url":"http://unused:8123","db":"history"}`, `{"create":true}`, nil},
		{"Elasticsearch missing types", `{"provider":"elasticsearch","url":"http://unused:9200"}`, `{"create":true}`, nil},
		{"SQL schema", `{"provider":"sql","types":["uint"]}`, `{"create":true}`, nil},
		{"ClickHouse history type", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["unknown"]}`, `{"create":true}`, nil},
		{"Elasticsearch history type", `{"provider":"elasticsearch","url":"http://unused:9200","types":["json_pipeline"]}`, `{"create":true}`, nil},
		{"history certificate escape", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["uint"],"ssl_cert_file":"../client.pem"}`, `{"create":true}`, nil},
		{"history key escape", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["uint"],"ssl_key_file":"certs/../../client.key"}`, `{"create":true}`, nil},
		{"history certificate field and variable", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["uint"],"ssl_cert_file":"client.pem"}`, `{"create":true}`,
			map[string]string{"ZBX_HISTORYPROVIDER_1_SSL_CERTFILE": "/custom/client.pem"}},
		{"history key field and variable", `{"provider":"clickhouse","url":"http://unused:8123","db":"history","types":["uint"],"ssl_key_file":"client.key"}`, `{"create":true}`,
			map[string]string{"ZBX_HISTORYPROVIDER_1_SSL_KEYFILE": "/custom/client.key"}},
		{"history without schema", `{"provider":"elasticsearch","url":"http://unused:9200","types":["uint"],"ssl_ca_location":"/custom/ca"}`, "", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprintln(w, "1")
			}))
			defer endpoint.Close()
			env := bootstrap.Environment{
				"ZBX_HISTORYPROVIDER_0":        fmt.Sprintf(`{"provider":"clickhouse","url":%q,"db":"history","types":["uint"]}`, endpoint.URL),
				"ZBX_HISTORYPROVIDER_0_SCHEMA": `{"create":true}`,
				"ZBX_HISTORYPROVIDER_1":        test.provider,
				"ZBX_HISTORYPROVIDER_1_SCHEMA": test.options,
				"ZBX_SSLCALOCATION":            filepath.Join(t.TempDir(), "missing"),
			}
			for name, value := range test.env {
				env[name] = value
			}
			if _, err := ConfigureHistory(env); err == nil || !strings.Contains(err.Error(), "ZBX_HISTORYPROVIDER_1") {
				t.Fatalf("expected second provider error, got %v", err)
			}
			if calls != 0 {
				t.Fatal("database contacted before all providers were validated")
			}
		})
	}
}
func prepareCADirs(t *testing.T, env bootstrap.Environment) {
	t.Helper()
	home := t.TempDir()
	env["ZABBIX_USER_HOME_DIR"] = home
	env["ZBX_SSLCALOCATION"] = filepath.Join(home, "ssl", "ssl_ca_internal")
	for _, dir := range []string{filepath.Join(home, "ssl", "ssl_ca"), env["ZBX_SSLCALOCATION"]} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClickHouseConnectionUsesProviderCADirectory(t *testing.T) {
	providerCA := filepath.Join(t.TempDir(), "provider-ca")
	globalCA := filepath.Join(t.TempDir(), "global-ca")
	conn, err := clickHouseConnection(context.Background(), bootstrap.Environment{
		"ZBX_SSLCALOCATION": globalCA,
	}, "history", map[string]any{
		"url":             "https://clickhouse:8443",
		"ssl_ca_location": providerCA,
	})
	if err != nil {
		t.Fatal(err)
	}
	if conn.CADirectory != providerCA {
		t.Fatalf("CA directory=%q, want provider-specific %q", conn.CADirectory, providerCA)
	}
}
