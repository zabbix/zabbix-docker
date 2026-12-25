package secrets

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/storageprovider"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestSecretPlanDoesNotModifyEnvironment(t *testing.T) {
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":                 `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_0_PASSWORD":        "secret",
		"ZBX_HISTORYPROVIDER_0_SSL_CA":          "certificate",
		"ZBX_TELEMETRYPROVIDER_0":               `{"provider":"clickhouse"}`,
		"ZBX_TELEMETRYPROVIDER_0_PASSWORD_FILE": "password",
		"ZABBIX_USER_HOME_DIR":                  t.TempDir(),
	}
	for _, component := range []Component{ServerMySQL, ProxyMySQL, WebMySQL} {
		input := maps.Clone(env)
		if _, err := secretPlan(input, component, Service); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(input, env) {
			t.Errorf("secretPlan modified the environment for %s", component)
		}
	}
}

func TestResolveSecretsDropsUnsupportedProxyProviderSources(t *testing.T) {
	useSecretRoots(t)
	const variable = "ZBX_HISTORYPROVIDER_0_PASSWORD"
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0": `{"provider":"clickhouse"}`,
		variable:                "secret",
		"ZABBIX_USER_HOME_DIR":  t.TempDir(),
	}
	if err := Resolve(env, ProxyMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	if _, exists := env[variable]; exists {
		t.Fatalf("Resolve left unsupported %s", variable)
	}
}

func TestInitDBOnlyResolvesVaultForDatabaseCredentials(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{"ZBX_VAULT": "HashiCorp", "VAULT_TOKEN_FILE": "missing"}
	if err := Resolve(env, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	env["ZBX_VAULTDBPATH"] = "secret/database"
	testutil.CheckError(t, Resolve(env, ServerMySQL, InitDB), "VAULT_TOKEN_FILE")
}

func TestCyberArkIgnoresHashiCorpSecrets(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{
		"ZBX_VAULT":                 "CyberArk",
		"VAULT_TOKEN_FILE":          "missing",
		"ZBX_VAULTAPPROLEID_FILE":   "missing",
		"ZBX_VAULTAPPSECRETID_FILE": "missing",
	}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresServerKeepsAdminCredentialsWithVault(t *testing.T) {
	_, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "admin-password"), "secret")
	for _, command := range []Command{InitDB, Service} {
		env := bootstrap.Environment{
			"ZBX_VAULTDBPATH":        "secret/database",
			"POSTGRES_USER":          "admin",
			"POSTGRES_PASSWORD_FILE": "admin-password",
		}
		if err := Resolve(env, ServerPgSQL, command); err != nil {
			t.Fatal(err)
		}
		if env["POSTGRES_USER"] != "admin" || env["POSTGRES_PASSWORD"] != "secret" {
			t.Errorf("%s dropped PostgreSQL admin credentials", command)
		}
	}
}

func TestResolveSecretsIgnoresLocalDatabaseCredentialsWithVault(t *testing.T) {
	_, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "root-password"), "secret")
	mysql := bootstrap.Environment{
		"ZBX_VAULTDBPATH":          "secret/database",
		"MYSQL_USER_FILE":          "missing",
		"MYSQL_PASSWORD_FILE":      "missing",
		"MYSQL_ROOT_USER":          "admin",
		"MYSQL_ROOT_PASSWORD_FILE": "root-password",
	}
	if err := Resolve(mysql, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	if mysql["MYSQL_ROOT_USER"] != "admin" || mysql["MYSQL_ROOT_PASSWORD"] != "secret" {
		t.Error("MySQL root credentials were not preserved")
	}

	postgres := bootstrap.Environment{
		"ZBX_VAULTDBPATH":        "secret/database",
		"POSTGRES_USER_FILE":     "missing",
		"POSTGRES_PASSWORD_FILE": "missing",
	}
	if err := Resolve(postgres, WebPgSQL, Service); err != nil {
		t.Fatal(err)
	}
	for prefix, env := range map[string]bootstrap.Environment{"MYSQL": mysql, "POSTGRES": postgres} {
		for _, suffix := range []string{"_USER", "_PASSWORD", "_USER_FILE", "_PASSWORD_FILE"} {
			if _, exists := env[prefix+suffix]; exists {
				t.Errorf("inactive %s was not removed", prefix+suffix)
			}
		}
	}
}

func TestWebIgnoresMySQLRootCredentials(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{"MYSQL_ROOT_USER": "root", "MYSQL_ROOT_PASSWORD_FILE": "missing"}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	for name := range env {
		if strings.HasPrefix(name, "MYSQL_ROOT_") {
			t.Errorf("unexpected %s", name)
		}
	}
}

func TestWebHistoryProviderCredentials(t *testing.T) {
	external, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "user"), "alice")
	testutil.WriteFile(t, filepath.Join(external, "providers", "history-0", "password"), "secret")
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDERS":               `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDERS_USERNAME_FILE": "user",
		"ZBX_HISTORYPROVIDERS_PASSWORD_FILE": "password",
	}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_HISTORYPROVIDERS_USERNAME"] != "alice" || env["ZBX_HISTORYPROVIDERS_PASSWORD"] != "secret" {
		t.Fatal("unindexed history credentials were not resolved")
	}
	env = bootstrap.Environment{"ZBX_HISTORYPROVIDERS_PASSWORD": ""}
	if err := Resolve(env, WebPgSQL, Service); err != nil {
		t.Fatal(err)
	}
	if _, ok := env["ZBX_HISTORYPROVIDERS_PASSWORD"]; ok {
		t.Fatal("empty history password was not removed")
	}
}

func TestResolveSecretsRejectsCredentialsWithoutProvider(t *testing.T) {
	useSecretRoots(t)
	for _, name := range []string{"ZBX_HISTORYPROVIDER_0_PASSWORD_FILE", "ZBX_TELEMETRYPROVIDER_0_SSL_CERTFILE"} {
		env := bootstrap.Environment{name: "missing"}
		testutil.CheckError(t, Resolve(env, ServerMySQL, Service), name+" requires a matching JSON provider")
	}
}

func TestResolveSecretsScopesHistoryProviderSecrets(t *testing.T) {
	const provider = `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`
	tests := []struct {
		name      string
		component Component
		variable  string
		wantError bool
	}{
		{
			name: "web ignores TLS file", component: WebMySQL,
			variable: "ZBX_HISTORYPROVIDER_0_SSL_CERTFILE",
		},
		{
			name: "web ignores TLS key password", component: WebPgSQL,
			variable: "ZBX_HISTORYPROVIDER_0_SSL_KEY_PASSWORD",
		},
		{
			name: "web ignores TLS key password file", component: WebMySQL,
			variable: "ZBX_HISTORYPROVIDER_0_SSL_KEY_PASSWORD_FILE",
		},
		{
			name: "server validates TLS key password file", component: ServerMySQL,
			variable: "ZBX_HISTORYPROVIDER_0_SSL_KEY_PASSWORD_FILE", wantError: true,
		},
		{
			name: "server validates TLS file", component: ServerMySQL,
			variable: "ZBX_HISTORYPROVIDER_0_SSL_CERTFILE", wantError: true,
		},
		{
			name: "web validates username file", component: WebMySQL,
			variable: "ZBX_HISTORYPROVIDER_0_USERNAME_FILE", wantError: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useSecretRoots(t)
			env := bootstrap.Environment{
				"ZABBIX_USER_HOME_DIR":  t.TempDir(),
				"ZBX_HISTORYPROVIDER_0": provider,
				test.variable:           "missing",
			}
			err := Resolve(env, test.component, Service)
			if test.wantError {
				if err == nil || !strings.Contains(err.Error(), test.variable) {
					t.Fatalf("Resolve() error = %v, want %s context", err, test.variable)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := env[test.variable]; exists {
				t.Fatalf("unused %s was not removed", test.variable)
			}
		})
	}
}

func TestResolveSecretsDiscardsProviderLocationInputs(t *testing.T) {
	const provider = `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`
	for _, family := range []string{"HISTORY", "TELEMETRY"} {
		for _, secret := range []string{"CA", "CERT", "KEY"} {
			variable := "ZBX_" + family + "PROVIDER_0_SSL_" + secret + "LOCATION"
			t.Run(family+" "+secret, func(t *testing.T) {
				useSecretRoots(t)
				env := bootstrap.Environment{
					"ZABBIX_USER_HOME_DIR":         t.TempDir(),
					"ZBX_" + family + "PROVIDER_0": provider,
					variable:                       "/user/supplied",
				}
				if err := Resolve(env, ServerMySQL, Service); err != nil {
					t.Fatal(err)
				}
				if _, exists := env[variable]; exists {
					t.Fatalf("internal output variable %s was not removed", variable)
				}
			})
		}
	}
}

func TestResolveSecretsGeneratesTelemetryProviderCALocation(t *testing.T) {
	for name, component := range map[string]Component{
		"server": ServerMySQL,
		"proxy":  ProxyMySQL,
	} {
		t.Run(name, func(t *testing.T) {
			external, internal, _ := useSecretRoots(t)
			testutil.WriteFile(t, filepath.Join(external, "providers", "telemetry-0", "ca.pem"), "certificate")
			env := bootstrap.Environment{
				"ZABBIX_USER_HOME_DIR":                   t.TempDir(),
				"ZBX_TELEMETRYPROVIDER_0":                `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`,
				"ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE":     "ca.pem",
				"ZBX_TELEMETRYPROVIDER_0_SSL_CALOCATION": "/user/supplied",
			}
			if err := Resolve(env, component, Service); err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(internal, "providers", "telemetry-0", "ca")
			if _, exists := env["ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE"]; exists {
				t.Fatal("native telemetry should only use the CA directory")
			}
			if env["ZBX_TELEMETRYPROVIDER_0_SSL_CALOCATION"] != want {
				t.Fatalf("CA location = %q, want %q", env["ZBX_TELEMETRYPROVIDER_0_SSL_CALOCATION"], want)
			}
		})
	}
}

func TestResolveSecretsNamesInlineTelemetryCAForRehash(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR":           t.TempDir(),
		"ZBX_TELEMETRYPROVIDER_0":        `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`,
		"ZBX_TELEMETRYPROVIDER_0_SSL_CA": "certificate",
	}
	if err := Resolve(env, ProxyMySQL, Service); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(internal, "providers", "telemetry-0", "ca", "ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE.pem")
	if data := testutil.ReadFile(t, path); data != "certificate" {
		t.Fatalf("generated CA=%q", data)
	}
	if _, exists := env["ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE"]; exists {
		t.Fatal("native telemetry should only use the CA directory")
	}
	if _, err := os.Stat(filepath.Join(internal, "providers", "telemetry-0", "ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE")); !os.IsNotExist(err) {
		t.Fatalf("unexpected intermediate CA file: %v", err)
	}
}

func TestResolveSecretsKeepsWebTelemetryCAAsFile(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	path := filepath.Join(external, "providers", "telemetry-0", "ca.pem")
	testutil.WriteFile(t, path, "certificate")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR":               t.TempDir(),
		"ZBX_TELEMETRYPROVIDER_0":            `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`,
		"ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE": "ca.pem",
	}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE"] != path {
		t.Fatalf("CA file=%q, want %q", env["ZBX_TELEMETRYPROVIDER_0_SSL_CAFILE"], path)
	}
	if env["ZBX_TELEMETRYPROVIDER_0_SSL_CALOCATION"] != "" {
		t.Fatalf("CA location=%q, want empty", env["ZBX_TELEMETRYPROVIDER_0_SSL_CALOCATION"])
	}
	if _, err := os.Stat(filepath.Join(internal, "providers", "telemetry-0", "ca")); !os.IsNotExist(err) {
		t.Fatalf("web telemetry CA was copied into a managed directory: %v", err)
	}
}

func TestHistoryCARequiresClickHouse(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	for _, provider := range []string{"sql", "elasticsearch"} {
		env := bootstrap.Environment{
			"ZBX_HISTORYPROVIDER_0_SCHEMA": "{}",
			"ZBX_HISTORYPROVIDER_0":        `{"provider":"` + provider + `"}`,
			"ZBX_HISTORYPROVIDER_0_SSL_CA": "certificate",
		}
		testutil.CheckError(t, Resolve(env, ServerMySQL, InitHistory), "only supported by ClickHouse")
	}
	if _, err := os.Stat(filepath.Join(internal, "ssl", "ca")); !os.IsNotExist(err) {
		t.Fatalf("unexpected global CA directory: %v", err)
	}
}

func TestInlineHistoryTLSUsesOnlySharedDirectories(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0_SCHEMA":   "{}",
		"ZBX_HISTORYPROVIDER_0":          `{'provider':'clickhouse'}`,
		"ZBX_HISTORYPROVIDER_0_SSL_CA":   "ca",
		"ZBX_HISTORYPROVIDER_0_SSL_KEY":  "key",
		"ZBX_HISTORYPROVIDER_0_SSL_CERT": "cert",
	}
	if err := Resolve(env, ServerMySQL, InitHistory); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"ca/ZBX_HISTORYPROVIDER_0_SSL_CAFILE.pem":      "ca",
		"keys/ZBX_HISTORYPROVIDER_0_SSL_KEYFILE.key":   "key",
		"certs/ZBX_HISTORYPROVIDER_0_SSL_CERTFILE.pem": "cert",
	} {
		if got := testutil.ReadFile(t, filepath.Join(internal, "ssl", filepath.FromSlash(path))); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(internal, "providers")); !os.IsNotExist(err) {
		t.Fatalf("unexpected intermediate provider directory: %v", err)
	}
}

func TestInlineHistoryKeyRejectsNameConflict(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	name := "ZBX_HISTORYPROVIDER_0_SSL_KEYFILE.key"
	testutil.WriteFile(t, filepath.Join(external, "ssl", "keys", name), "existing key")
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":         `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_0_SSL_KEY": "inline key",
	}
	testutil.CheckError(t, Resolve(env, ServerMySQL, Service), name)
}

func TestResolveSecretsUsesGlobalLocationsForHistoryProviderTLS(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	providerDir := filepath.Join(external, "providers", "history-0")
	testutil.WriteFile(t, filepath.Join(providerDir, "ca.pem"), "ca")
	testutil.WriteFile(t, filepath.Join(providerDir, "client.pem"), "certificate")
	testutil.WriteFile(t, filepath.Join(providerDir, "client.key"), "key")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR":                   t.TempDir(),
		"ZBX_HISTORYPROVIDER_0":                  `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`,
		"ZBX_HISTORYPROVIDER_0_SSL_CAFILE":       "ca.pem",
		"ZBX_HISTORYPROVIDER_0_SSL_CERTFILE":     "client.pem",
		"ZBX_HISTORYPROVIDER_0_SSL_KEYFILE":      "client.key",
		"ZBX_HISTORYPROVIDER_0_SSL_CALOCATION":   "/user/ca",
		"ZBX_HISTORYPROVIDER_0_SSL_CERTLOCATION": "/user/certs",
		"ZBX_HISTORYPROVIDER_0_SSL_KEYLOCATION":  "/user/keys",
	}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}

	locations := map[string]string{
		"ZBX_SSLCALOCATION":   filepath.Join(internal, "ssl", "ca"),
		"ZBX_SSLCERTLOCATION": filepath.Join(internal, "ssl", "certs"),
		"ZBX_SSLKEYLOCATION":  filepath.Join(internal, "ssl", "keys"),
	}
	for variable, want := range locations {
		if env[variable] != want {
			t.Errorf("%s=%q, want %q", variable, env[variable], want)
		}
	}
	for _, variable := range []string{
		"ZBX_HISTORYPROVIDER_0_SSL_CALOCATION",
		"ZBX_HISTORYPROVIDER_0_SSL_CERTLOCATION",
		"ZBX_HISTORYPROVIDER_0_SSL_KEYLOCATION",
	} {
		if _, exists := env[variable]; exists {
			t.Errorf("unsupported provider location %s remains", variable)
		}
	}
	for variable, content := range map[string]string{
		"ZBX_HISTORYPROVIDER_0_SSL_CERTFILE": "certificate",
		"ZBX_HISTORYPROVIDER_0_SSL_KEYFILE":  "key",
	} {
		name := env[variable]
		if filepath.IsAbs(name) {
			t.Errorf("%s=%q, want file name", variable, name)
			continue
		}
		directory := env["ZBX_SSLCERTLOCATION"]
		if strings.HasSuffix(variable, "KEYFILE") {
			directory = env["ZBX_SSLKEYLOCATION"]
		}
		if data := testutil.ReadFile(t, filepath.Join(directory, name)); data != content {
			t.Errorf("%s content=%q", variable, data)
		}
	}
	if _, exists := env["ZBX_HISTORYPROVIDER_0_SSL_CAFILE"]; exists {
		t.Error("history provider CA file remains provider-specific")
	}
}

func TestBridgeRejectsConflictingCAInputs(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{
		"ZBX_TLSMODE":   "mtls",
		"ZBX_TLSCA":     "inline CA",
		"ZBX_TLSCAFILE": "/etc/zabbix/ca.pem",
	}
	testutil.CheckError(t, Resolve(env, Bridge, Service), "both variables ZBX_TLSCA and ZBX_TLSCAFILE are set")
}

func TestHistoryAbsoluteTLSPathsUseSharedDirectories(t *testing.T) {
	useSecretRoots(t)
	const name = "ZBX_HISTORYPROVIDER_0"
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "client.crt"), filepath.Join(dir, "client.key")
	testutil.WriteFile(t, cert, "certificate")
	testutil.WriteFile(t, key, "key")
	env := bootstrap.Environment{name: `{"provider":"clickhouse","ssl_cert_file":"` + filepath.ToSlash(cert) + `","ssl_key_file":"` + filepath.ToSlash(key) + `"}`}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	config, err := storageprovider.NewConfiguration(env, storageprovider.History)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.ConfigureNative(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(env[name], "_location") {
		t.Fatalf("unexpected TLS location in %s", env[name])
	}
	for _, test := range []struct{ field, location, file, content string }{
		{"ssl_cert_file", "ZBX_SSLCERTLOCATION", name + "_SSL_CERTFILE.crt", "certificate"},
		{"ssl_key_file", "ZBX_SSLKEYLOCATION", name + "_SSL_KEYFILE.key", "key"},
	} {
		if !strings.Contains(env[name], test.field+`="`+test.file+`"`) || testutil.ReadFile(t, filepath.Join(env[test.location], test.file)) != test.content {
			t.Errorf("unexpected %s in %s", test.field, env[name])
		}
	}
}

func TestInitValidatesOnlySelectedProviderIndices(t *testing.T) {
	useSecretRoots(t)
	for _, test := range []struct {
		command Command
		invalid string
	}{
		{InitHistory, "ZBX_TELEMETRYPROVIDER_bad"},
		{InitTelemetry, "ZBX_HISTORYPROVIDER_bad"},
	} {
		env := bootstrap.Environment{test.invalid: "{}"}
		if err := Resolve(env, ServerMySQL, test.command); err != nil {
			t.Errorf("%s checked unrelated provider: %v", test.command, err)
		}
		if err := Resolve(env, ServerMySQL, Service); err == nil {
			t.Errorf("service accepted %s", test.invalid)
		}
	}
}

func TestHistoryProviderTLSKeepsVaultFilesInSharedLocations(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "ssl", "certs", "team", "vault.pem"), "vault")
	testutil.WriteFile(t, filepath.Join(external, "ssl", "certs", "team", "client.pem"), "client")
	testutil.WriteFile(t, filepath.Join(external, "providers", "history-0", "client.pem"), "history")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR":               t.TempDir(),
		"ZBX_VAULT":                          "CyberArk",
		"ZBX_SSLCERTLOCATION":                filepath.Join(external, "ssl", "certs"),
		"ZBX_SSLKEYLOCATION":                 filepath.Join(external, "ssl", "keys"),
		"ZBX_VAULTTLSCERTFILE":               "team/vault.pem",
		"ZBX_VAULTTLSKEY":                    "vault key",
		"ZBX_HISTORYPROVIDER_0":              `{"provider":"clickhouse","url":"https://clickhouse:8443","db":"zabbix"}`,
		"ZBX_HISTORYPROVIDER_0_SSL_CERTFILE": "client.pem",
		"ZBX_HISTORYPROVIDER_0_SSL_KEY":      "history key",
	}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	wantLocation := filepath.Join(internal, "ssl", "certs")
	if got := testutil.ReadFile(t, filepath.Join(wantLocation, "team", "client.pem")); got != "client" {
		t.Fatal("missing nested client certificate")
	}
	if env["ZBX_SSLCERTLOCATION"] != wantLocation {
		t.Fatalf("ZBX_SSLCERTLOCATION=%q, want %q", env["ZBX_SSLCERTLOCATION"], wantLocation)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != filepath.Join(wantLocation, "team", "vault.pem") {
		t.Fatalf("ZBX_VAULTTLSCERTFILE=%q", env["ZBX_VAULTTLSCERTFILE"])
	}
	if got := testutil.ReadFile(t, env["ZBX_VAULTTLSCERTFILE"]); got != "vault" {
		t.Fatal("history provider setup replaced the Vault certificate")
	}
	if got := testutil.ReadFile(t, env["ZBX_VAULTTLSKEYFILE"]); got != "vault key" {
		t.Fatal("history provider setup replaced the Vault key")
	}
	historyKey := filepath.Join(env["ZBX_SSLKEYLOCATION"], env["ZBX_HISTORYPROVIDER_0_SSL_KEYFILE"])
	if got := testutil.ReadFile(t, historyKey); got != "history key" {
		t.Fatal("missing or incorrect history provider key")
	}
	if err := SetVaultTLSFileNames(env); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != "team/vault.pem" {
		t.Fatalf("native Vault certificate=%q, want file name", env["ZBX_VAULTTLSCERTFILE"])
	}
}
