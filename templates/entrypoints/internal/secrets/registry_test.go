package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestSecretPlanDoesNotModifyEnvironment(t *testing.T) {
	const variable = "ZBX_HISTORYPROVIDER_0_PASSWORD"
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0": `{"provider":"clickhouse"}`,
		variable:                "secret",
		"ZABBIX_USER_HOME_DIR":  t.TempDir(),
	}
	if _, err := secretPlan(env, ProxyMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env[variable] != "secret" {
		t.Fatalf("secretPlan modified %s", variable)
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

func TestSecretPlanDisablesLocalDatabaseCredentialsWithVault(t *testing.T) {
	tests := []struct {
		name      string
		component Component
		want      map[string]bool
	}{
		{
			name:      "MySQL",
			component: ServerMySQL,
			want: map[string]bool{
				"MYSQL_USER":          false,
				"MYSQL_PASSWORD":      false,
				"MYSQL_ROOT_USER":     true,
				"MYSQL_ROOT_PASSWORD": true,
			},
		},
		{
			name:      "PostgreSQL",
			component: ServerPgSQL,
			want: map[string]bool{
				"POSTGRES_USER":     false,
				"POSTGRES_PASSWORD": false,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := bootstrap.Environment{"ZBX_VAULTDBPATH": "secret/database"}
			p, err := secretPlan(env, test.component, InitDB)
			if err != nil {
				t.Fatal(err)
			}
			checkActiveSecrets(t, p.values, test.want)
		})
	}
}

func checkActiveSecrets(t *testing.T, values []valueSecretSpec, want map[string]bool) {
	t.Helper()
	got := make(map[string]bool)
	for _, secret := range values {
		got[secret.name] = secret.active
	}
	for name, wantActive := range want {
		active, found := got[name]
		if !found || active != wantActive {
			t.Errorf("%s active = %t, found = %t; want %t", name, active, found, wantActive)
		}
	}
}

func TestResolveSecretsIgnoresLocalDatabaseFilesWithVault(t *testing.T) {
	tests := []struct {
		name      string
		component Component
		file      string
	}{
		{name: "MySQL user", component: ServerMySQL, file: "MYSQL_USER_FILE"},
		{name: "MySQL password", component: ServerMySQL, file: "MYSQL_PASSWORD_FILE"},
		{name: "PostgreSQL user", component: ServerPgSQL, file: "POSTGRES_USER_FILE"},
		{name: "PostgreSQL password", component: ServerPgSQL, file: "POSTGRES_PASSWORD_FILE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useSecretRoots(t)
			env := bootstrap.Environment{
				"ZABBIX_USER_HOME_DIR": t.TempDir(),
				"ZBX_VAULTDBPATH":      "secret/database",
				test.file:              "missing",
			}
			if err := Resolve(env, test.component, InitDB); err != nil {
				t.Fatal(err)
			}
			if _, exists := env[test.file]; exists {
				t.Fatalf("inactive %s was not removed", test.file)
			}
		})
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
	if data, err := os.ReadFile(path); err != nil || string(data) != "certificate" {
		t.Fatalf("generated CA=%q, err=%v", data, err)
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
