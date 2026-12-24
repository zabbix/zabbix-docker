package secrets

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func useSecretRoots(t *testing.T) (external, internal, standard string) {
	t.Helper()
	oldExternal, oldInternal, oldStandard := externalSecretsRoot, internalSecretsRoot, dockerSecretsRoot
	root := t.TempDir()
	external = filepath.Join(root, "external")
	internal = filepath.Join(root, "internal")
	standard = filepath.Join(root, "docker")
	externalSecretsRoot, internalSecretsRoot, dockerSecretsRoot = external, internal, standard
	t.Cleanup(func() {
		externalSecretsRoot, internalSecretsRoot, dockerSecretsRoot = oldExternal, oldInternal, oldStandard
	})
	return external, internal, standard
}

func TestResolveSecretsMaterializesInline(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	env := bootstrap.Environment{"ZBX_TLSACCEPT": "cert", "ZBX_TLSCERT": "certificate"}
	if err := Resolve(env, MCPServer, Service); err != nil {
		t.Fatal(err)
	}
	if _, exists := env["ZBX_TLSCERT"]; exists {
		t.Fatal("inline secret was not removed")
	}
	want := filepath.Join(internal, "tls", "ZBX_TLSCERTFILE")
	if env["ZBX_TLSCERTFILE"] != want {
		t.Fatalf("ZBX_TLSCERTFILE=%q, want %q", env["ZBX_TLSCERTFILE"], want)
	}
	data, err := os.ReadFile(want)
	if err != nil || string(data) != "certificate" {
		t.Fatalf("generated secret=%q, %v", data, err)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("generated secret mode=%v", info.Mode().Perm())
	}
}

func TestResolveSecretsPrefersDockerSecrets(t *testing.T) {
	external, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "database", "password"), "new")
	testutil.WriteFile(t, filepath.Join(standard, "password"), "standard")
	env := bootstrap.Environment{"MYSQL_PASSWORD_FILE": "password"}
	warning := testutil.CaptureStderr(t, func() {
		if err := Resolve(env, ServerMySQL, InitDB); err != nil {
			t.Fatal(err)
		}
	})
	if env["MYSQL_PASSWORD"] != "standard" {
		t.Fatalf("MYSQL_PASSWORD=%q, want standard source", env["MYSQL_PASSWORD"])
	}
	if !strings.Contains(warning, "using standard Docker secret") {
		t.Fatalf("warning=%q, want standard secret selection", warning)
	}
}

func TestResolveSecretsAcceptsExplicitEmptyFile(t *testing.T) {
	_, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "password"), "")
	env := bootstrap.Environment{"MYSQL_PASSWORD_FILE": "password"}
	if err := Resolve(env, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	if value, exists := env["MYSQL_PASSWORD"]; !exists || value != "" {
		t.Fatalf("empty secret was not preserved: value=%q, exists=%v", value, exists)
	}
	if _, exists := env["MYSQL_PASSWORD_FILE"]; exists {
		t.Fatal("MYSQL_PASSWORD_FILE was not removed")
	}
}

func TestResolveSecretsDropsExplicitlyEmptySources(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{"MYSQL_PASSWORD": "", "MYSQL_PASSWORD_FILE": ""}
	if err := Resolve(env, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"MYSQL_PASSWORD", "MYSQL_PASSWORD_FILE"} {
		if _, exists := env[name]; exists {
			t.Fatalf("empty source %s was not removed", name)
		}
	}
}

func TestResolveSecretsRejectsNewAndDeprecatedFile(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	home := t.TempDir()
	testutil.WriteFile(t, filepath.Join(external, "tls", "cert.pem"), "new")
	testutil.WriteFile(t, filepath.Join(home, "enc", "cert.pem"), "legacy")
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": home, "ZBX_TLSCERTFILE": "cert.pem"}
	err := Resolve(env, Agent, Service)
	if err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("Resolve() error=%v, want duplicate-location error", err)
	}
}

func TestResolveSecretsDoesNotUseLegacyPathsForEightZeroSecrets(t *testing.T) {
	const provider = `{"provider":"clickhouse"}`
	for _, test := range []struct {
		name      string
		component Component
		command   Command
		env       bootstrap.Environment
		legacy    func(home string) string
		current   string
	}{
		{
			"proxy APM",
			ProxySQLite,
			Service,
			bootstrap.Environment{"ZBX_APMTLSCERTFILE": "cert.pem", "ZBX_STARTAPMCOLLECTOR": "1"},
			func(home string) string { return filepath.Join(home, "enc", "cert.pem") },
			"apm/cert.pem",
		},
		{
			"web APM",
			WebMySQL,
			Service,
			bootstrap.Environment{"ZBX_APM_CAFILE": "ca.pem"},
			func(home string) string { return filepath.Join(home, "ssl", "ssl_ca", "ca.pem") },
			"apm/ca.pem",
		},
		{
			"history provider",
			ServerMySQL,
			InitHistory,
			bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": provider, "ZBX_HISTORYPROVIDER_0_SCHEMA": "{}", "ZBX_HISTORYPROVIDER_0_SSL_CERTFILE": "cert.pem"},
			func(home string) string { return filepath.Join(home, "enc", "cert.pem") },
			"providers/history-0/cert.pem",
		},
		{
			"telemetry provider",
			ProxySQLite,
			InitTelemetry,
			bootstrap.Environment{"ZBX_TELEMETRYPROVIDER_0": provider, "ZBX_TELEMETRYPROVIDER_0_SCHEMA": "{}", "ZBX_TELEMETRYPROVIDER_0_SSL_CERTFILE": "cert.pem"},
			func(home string) string { return filepath.Join(home, "enc", "cert.pem") },
			"providers/telemetry-0/cert.pem",
		},
		{
			"bridge adapter listener TLS",
			Bridge,
			Service,
			bootstrap.Environment{"ZBX_TLSMODE": "tls", "ZBX_TLSCERTFILE": "cert.pem"},
			func(home string) string { return filepath.Join(home, "enc", "cert.pem") },
			"tls/cert.pem",
		},
		{
			"bridge adapter API TLS",
			Bridge,
			Service,
			bootstrap.Environment{"ZBX_ZABBIXAPITLSCONNECT": "verify_full", "ZBX_ZABBIXAPITLSCAFILE": "ca.pem"},
			func(home string) string { return filepath.Join(home, "enc", "ca.pem") },
			"tls/ca.pem",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			external, _, _ := useSecretRoots(t)
			home := t.TempDir()
			testutil.WriteFile(t, test.legacy(home), "legacy")
			test.env["ZABBIX_USER_HOME_DIR"] = home
			err := Resolve(test.env, test.component, test.command)
			want := filepath.Join(external, filepath.FromSlash(test.current))
			if err == nil || !strings.Contains(err.Error(), strconv.Quote(want)) {
				t.Fatalf("Resolve() error=%v, want missing file %q", err, want)
			}
		})
	}
}

func TestResolveSecretsUsesNewAPMPaths(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "apm", "cert.pem"), "certificate")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR":  t.TempDir(),
		"ZBX_APMTLSCERTFILE":    "cert.pem",
		"ZBX_STARTAPMCOLLECTOR": "1",
	}
	if err := Resolve(env, ProxySQLite, Service); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(external, "apm", "cert.pem"); env["ZBX_APMTLSCERTFILE"] != want {
		t.Fatalf("ZBX_APMTLSCERTFILE=%q, want %q", env["ZBX_APMTLSCERTFILE"], want)
	}
	if env["ZBX_SSLCALOCATION"] != "" {
		t.Fatalf("ZBX_SSLCALOCATION=%q, want empty", env["ZBX_SSLCALOCATION"])
	}
	if _, err := os.Stat(filepath.Join(internal, "ssl", "ca")); !os.IsNotExist(err) {
		t.Fatalf("global CA output exists without CA files: %v", err)
	}
}

func TestResolveSecretsPreparesConfiguredGlobalCA(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "ssl", "ca", "root.pem"), "certificate")
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": t.TempDir()}

	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(internal, "ssl", "ca")
	if env["ZBX_SSLCALOCATION"] != target {
		t.Fatalf("ZBX_SSLCALOCATION=%q, want %q", env["ZBX_SSLCALOCATION"], target)
	}
	if data, err := os.ReadFile(filepath.Join(target, "root.pem")); err != nil || string(data) != "certificate" {
		t.Fatalf("global CA=%q, %v", data, err)
	}
}

func TestResolveSecretsPreservesExplicitGlobalCA(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	explicit := t.TempDir()
	testutil.WriteFile(t, filepath.Join(explicit, "root.pem"), "certificate")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": t.TempDir(),
		"ZBX_SSLCALOCATION":    explicit,
	}

	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_SSLCALOCATION"] != explicit {
		t.Fatalf("ZBX_SSLCALOCATION=%q, want %q", env["ZBX_SSLCALOCATION"], explicit)
	}
	if _, err := os.Stat(filepath.Join(internal, "ssl", "ca")); !os.IsNotExist(err) {
		t.Fatalf("explicit CA directory was copied into managed storage: %v", err)
	}
}

func TestResolveSecretsDoesNotUseLegacyAPMCADirectory(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	home := t.TempDir()
	testutil.WriteFile(t, filepath.Join(home, "ssl", "ssl_ca", "legacy.pem"), "legacy")
	stale := filepath.Join(internal, "apm", "ca", "stale.pem")
	testutil.WriteFile(t, stale, "stale")
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": home}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_APM_CA_LOCATION"] != "" {
		t.Fatalf("ZBX_APM_CA_LOCATION=%q, want empty", env["ZBX_APM_CA_LOCATION"])
	}
	if _, err := os.Stat(filepath.Dir(stale)); !os.IsNotExist(err) {
		t.Fatalf("inactive managed APM CA directory was not removed: %v", err)
	}
}

func TestResolveSecretsUsesDedicatedAPMCADirectory(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "apm", "ca", "apm.pem"), "apm")
	testutil.WriteFile(t, filepath.Join(external, "ssl", "ca", "global.pem"), "global")
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": t.TempDir()}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(internal, "apm", "ca")
	if data, err := os.ReadFile(filepath.Join(target, "apm.pem")); err != nil || string(data) != "apm" {
		t.Fatalf("APM CA=%q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(target, "global.pem")); !os.IsNotExist(err) {
		t.Fatalf("global CA was copied into the APM CA directory: %v", err)
	}
}

func TestResolveSecretsKeepsWebAPMCAFileSeparate(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	path := filepath.Join(external, "apm", "ca.pem")
	testutil.WriteFile(t, path, "apm")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": t.TempDir(),
		"ZBX_APM_CAFILE":       "ca.pem",
	}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_APM_CAFILE"] != path {
		t.Fatalf("ZBX_APM_CAFILE=%q, want %q", env["ZBX_APM_CAFILE"], path)
	}
	if env["ZBX_APM_CA_LOCATION"] != "" {
		t.Fatalf("ZBX_APM_CA_LOCATION=%q, want empty", env["ZBX_APM_CA_LOCATION"])
	}
	if _, err := os.Stat(filepath.Join(internal, "apm", "ca")); !os.IsNotExist(err) {
		t.Fatalf("APM CA file was copied into a managed CA directory: %v", err)
	}
}

func symlinkOutside(t *testing.T, link string) {
	t.Helper()
	outside := filepath.Join(t.TempDir(), "outside.pem")
	testutil.WriteFile(t, outside, "outside")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
}

func TestResolveSecretsRejectsEscape(t *testing.T) {
	const provider = `{"provider":"clickhouse"}`
	for _, test := range []struct {
		name      string
		component Component
		command   Command
		env       bootstrap.Environment
		link      func(external, standard, home string) string
		want      string
	}{
		{"file secret", Agent, Service,
			bootstrap.Environment{"ZBX_TLSCERTFILE": "../cert.pem"}, nil, "escapes"},
		{"value secret", ServerMySQL, InitDB,
			bootstrap.Environment{"MYSQL_PASSWORD_FILE": "../password"}, nil, "escapes"},
		{"provider file", ServerMySQL, InitHistory,
			bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": provider, "ZBX_HISTORYPROVIDER_0_SCHEMA": "{}", "ZBX_HISTORYPROVIDER_0_SSL_CERTFILE": "a/../../cert.pem"}, nil, "escapes"},
		{"TLS file symlink", Agent, Service,
			bootstrap.Environment{"ZBX_TLSCERTFILE": "cert.pem"},
			func(external, _, _ string) string { return filepath.Join(external, "tls", "cert.pem") }, "outside"},
		{"deprecated location symlink", Agent, Service,
			bootstrap.Environment{"ZBX_TLSCERTFILE": "cert.pem"},
			func(_, _, home string) string { return filepath.Join(home, "enc", "cert.pem") }, "outside"},
		{"docker secrets symlink", ServerMySQL, InitDB,
			bootstrap.Environment{"ZBX_DBTLSCONNECT": "verify_ca", "ZBX_DBTLSCAFILE": "ca.pem"},
			func(_, standard, _ string) string { return filepath.Join(standard, "ca.pem") }, "outside"},
		{"provider symlink", ServerMySQL, InitHistory,
			bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": provider, "ZBX_HISTORYPROVIDER_0_SCHEMA": "{}", "ZBX_HISTORYPROVIDER_0_SSL_CERTFILE": "cert.pem"},
			func(external, _, _ string) string {
				return filepath.Join(external, "providers", "history-0", "cert.pem")
			}, "outside"},
		{"CA directory symlink", ServerMySQL, Service,
			bootstrap.Environment{},
			func(external, _, _ string) string { return filepath.Join(external, "ssl", "ca", "root.pem") }, "outside"},
	} {
		t.Run(test.name, func(t *testing.T) {
			external, _, standard := useSecretRoots(t)
			home := t.TempDir()
			if test.link != nil {
				symlinkOutside(t, test.link(external, standard, home))
			}
			test.env["ZABBIX_USER_HOME_DIR"] = home
			err := Resolve(test.env, test.component, test.command)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Resolve() error=%v, want %q", err, test.want)
			}
		})
	}
}

// Kubernetes Secret volumes expose keys as symlinks into ..data.
func TestResolveSecretsAcceptsProjectedVolumeLayout(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	for _, category := range []string{"tls", "ssl/ca", "ssl/certs"} {
		directory := filepath.Join(external, filepath.FromSlash(category))
		testutil.WriteFile(t, filepath.Join(directory, "..2026_11_06", "file.pem"), "data")
		if err := os.Symlink("..2026_11_06", filepath.Join(directory, "..data")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..data", "file.pem"), filepath.Join(directory, "file.pem")); err != nil {
			t.Fatal(err)
		}
	}

	projected := filepath.Join(external, "ssl", "certs")
	testutil.WriteFile(t, filepath.Join(projected, "..2026_11_06", "team", "client.pem"), "nested")
	if err := os.Symlink(filepath.Join("..data", "team"), filepath.Join(projected, "team")); err != nil {
		t.Fatal(err)
	}

	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": t.TempDir(), "ZBX_TLSCERTFILE": "file.pem"}
	if err := Resolve(env, Agent, Service); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(external, "tls", "file.pem"); env["ZBX_TLSCERTFILE"] != want {
		t.Fatalf("ZBX_TLSCERTFILE=%q, want %q", env["ZBX_TLSCERTFILE"], want)
	}

	env = bootstrap.Environment{"ZABBIX_USER_HOME_DIR": t.TempDir(), "ZBX_VAULT": "CyberArk", "ZBX_VAULTTLSCERT": "vault"}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	certs := env["ZBX_SSLCERTLOCATION"]
	if testutil.ReadFile(t, filepath.Join(certs, "team", "client.pem")) != "nested" {
		t.Fatal("nested projected certificate was not copied")
	}
	if testutil.ReadFile(t, filepath.Join(certs, "file.pem")) != "data" {
		t.Fatal("projected certificate was not copied")
	}
	if _, err := os.Stat(filepath.Join(certs, "..2026_11_06")); !os.IsNotExist(err) {
		t.Fatalf("unexpected Kubernetes data directory: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(internal, "ssl", "ca", "file.pem")); err != nil || string(data) != "data" {
		t.Fatalf("managed CA file=%q, %v", data, err)
	}
}

func TestResolveSecretsNormalizesAliases(t *testing.T) {
	useSecretRoots(t)
	cert := filepath.Join(t.TempDir(), "vault.pem")
	testutil.WriteFile(t, cert, "cert")
	env := bootstrap.Environment{
		"ZBX_VAULT":         "HashiCorp",
		"ZBX_VAULTDBPATH":   "secret/database",
		"ZBX_VAULTCERTFILE": cert,
	}
	if err := Resolve(env, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != cert {
		t.Fatalf("canonical alias=%q, want %q", env["ZBX_VAULTTLSCERTFILE"], cert)
	}
	if _, exists := env["ZBX_VAULTCERTFILE"]; exists {
		t.Fatal("legacy alias was not removed")
	}
}

func TestResolveSecretsUsesLegacyTLSDirectories(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	home := t.TempDir()
	cert := filepath.Join(home, "ssl", "certs", "team", "client.pem")
	key := filepath.Join(home, "ssl", "keys", "client.key")
	testutil.WriteFile(t, cert, "certificate")
	testutil.WriteFile(t, key, "private key")
	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": home,
		"ZBX_SSLCERTLOCATION":  filepath.Join(external, "ssl", "certs") + "/",
		"ZBX_VAULT":            "CyberArk",
		"ZBX_VAULTTLSCERTFILE": "team/client.pem",
		"ZBX_VAULTTLSKEYFILE":  "client.key",
	}
	warning := testutil.CaptureStderr(t, func() {
		if err := Resolve(env, ServerMySQL, Service); err != nil {
			t.Fatal(err)
		}
	})
	if env["ZBX_VAULTTLSCERTFILE"] != cert || env["ZBX_VAULTTLSKEYFILE"] != key {
		t.Fatalf("unexpected Vault TLS paths: %q, %q", env["ZBX_VAULTTLSCERTFILE"], env["ZBX_VAULTTLSKEYFILE"])
	}
	for _, name := range []string{"ZBX_SSLCERTLOCATION", "ZBX_SSLKEYLOCATION"} {
		if !strings.Contains(warning, name+" uses deprecated location") {
			t.Fatalf("missing warning for %s: %s", name, warning)
		}
	}
}

func TestResolveSecretsSelectsTLSDirectoriesIndependently(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	home := t.TempDir()
	certs := filepath.Join(external, "ssl", "certs") + "/"
	keys := filepath.Join(home, "ssl", "keys")
	testutil.WriteFile(t, filepath.Join(keys, "client.key"), "key")
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": home, "ZBX_SSLCERTLOCATION": certs}
	if err := Resolve(env, ProxySQLite, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_SSLCERTLOCATION"] != certs || env["ZBX_SSLKEYLOCATION"] != keys {
		t.Fatalf("unexpected TLS directories: %q, %q", env["ZBX_SSLCERTLOCATION"], env["ZBX_SSLKEYLOCATION"])
	}
}

func TestResolveSecretsRejectsAmbiguousTLSDirectories(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	home := t.TempDir()
	for _, root := range []string{external, home} {
		testutil.WriteFile(t, filepath.Join(root, "ssl", "keys", "team", "client.key"), "key")
	}
	env := bootstrap.Environment{"ZABBIX_USER_HOME_DIR": home, "ZBX_SSLKEYLOCATION": filepath.Join(external, "ssl", "keys") + "/"}
	testutil.CheckError(t, Resolve(env, ProxyMySQL, Service), "ZBX_SSLKEYLOCATION: both")

	custom := t.TempDir()
	env["ZBX_SSLKEYLOCATION"] = custom
	if err := Resolve(env, ProxyMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_SSLKEYLOCATION"] != custom {
		t.Fatalf("ZBX_SSLKEYLOCATION=%q, want %q", env["ZBX_SSLKEYLOCATION"], custom)
	}
}

func TestResolveSecretsUsesVaultTLSFileNamesForServer(t *testing.T) {
	useSecretRoots(t)
	custom := t.TempDir()
	cert := filepath.Join(custom, "certs", "client.pem")
	key := filepath.Join(custom, "keys", "client.key")
	testutil.WriteFile(t, cert, "certificate")
	testutil.WriteFile(t, key, "private key")

	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": t.TempDir(),
		"ZBX_SSLCERTLOCATION":  filepath.Dir(cert),
		"ZBX_SSLKEYLOCATION":   filepath.Dir(key),
		"ZBX_VAULT":            "CyberArk",
		"ZBX_VAULTTLSCERTFILE": "client.pem",
		"ZBX_VAULTTLSKEYFILE":  "client.key",
	}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}

	if env["ZBX_VAULTTLSCERTFILE"] != cert || env["ZBX_VAULTTLSKEYFILE"] != key {
		t.Fatalf("resolved Vault TLS paths=%q/%q, want %q/%q", env["ZBX_VAULTTLSCERTFILE"], env["ZBX_VAULTTLSKEYFILE"], cert, key)
	}
	if err := SetVaultTLSFileNames(env); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != "client.pem" || env["ZBX_VAULTTLSKEYFILE"] != "client.key" {
		t.Fatalf("Vault TLS files=%q/%q, want file names", env["ZBX_VAULTTLSCERTFILE"], env["ZBX_VAULTTLSKEYFILE"])
	}
}

func TestResolveSecretsKeepsVaultTLSPathForWeb(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	cert := filepath.Join(external, "vault", "client.pem")
	testutil.WriteFile(t, cert, "certificate")
	env := bootstrap.Environment{"ZBX_VAULT": "HashiCorp", "ZBX_VAULTTLSCERTFILE": "client.pem"}

	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != cert {
		t.Fatalf("ZBX_VAULTTLSCERTFILE=%q, want %q", env["ZBX_VAULTTLSCERTFILE"], cert)
	}
}

func TestResolveSecretsCopiesVaultTLSFilesOutsideSharedLocations(t *testing.T) {
	external, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "ssl", "certs", "web.pem"), "web certificate")
	testutil.WriteFile(t, filepath.Join(external, "ssl", "keys", "team", "web.key"), "web private key")
	cert := filepath.Join(t.TempDir(), "vault.pem")
	testutil.WriteFile(t, cert, "vault certificate")

	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": "ignored",
		"ZBX_SSLCERTLOCATION":  filepath.Join(external, "ssl", "certs"),
		"ZBX_SSLKEYLOCATION":   filepath.Join(external, "ssl", "keys"),
		"ZBX_VAULT":            "CyberArk",
		"ZBX_VAULTTLSCERTFILE": cert,
		"ZBX_VAULTTLSKEY":      "vault private key",
	}
	if err := Resolve(env, ProxyMySQL, Service); err != nil {
		t.Fatal(err)
	}

	certDir := filepath.Join(internal, "ssl", "certs")
	keyDir := filepath.Join(internal, "ssl", "keys")
	if env["ZBX_SSLCERTLOCATION"] != certDir || env["ZBX_SSLKEYLOCATION"] != keyDir {
		t.Fatalf("SSL locations=%q/%q, want %q/%q", env["ZBX_SSLCERTLOCATION"], env["ZBX_SSLKEYLOCATION"], certDir, keyDir)
	}
	for path, want := range map[string]string{
		filepath.Join(certDir, "web.pem"):              "web certificate",
		filepath.Join(certDir, "ZBX_VAULTTLSCERTFILE"): "vault certificate",
		filepath.Join(keyDir, "team", "web.key"):       "web private key",
		filepath.Join(keyDir, "ZBX_VAULTTLSKEYFILE"):   "vault private key",
	} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("%s=%q, %v; want %q", path, data, err, want)
		}
	}
	if env["ZBX_VAULTTLSCERTFILE"] != filepath.Join(certDir, "ZBX_VAULTTLSCERTFILE") ||
		env["ZBX_VAULTTLSKEYFILE"] != filepath.Join(keyDir, "ZBX_VAULTTLSKEYFILE") {
		t.Fatalf("resolved Vault TLS paths=%q/%q", env["ZBX_VAULTTLSCERTFILE"], env["ZBX_VAULTTLSKEYFILE"])
	}
	if err := SetVaultTLSFileNames(env); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_VAULTTLSCERTFILE"] != "ZBX_VAULTTLSCERTFILE" || env["ZBX_VAULTTLSKEYFILE"] != "ZBX_VAULTTLSKEYFILE" {
		t.Fatalf("Vault TLS files=%q/%q, want managed file names", env["ZBX_VAULTTLSCERTFILE"], env["ZBX_VAULTTLSKEYFILE"])
	}
}

func TestWithServiceSkipsCustomCommands(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	secret := filepath.Join(internal, "tls", "key")
	testutil.WriteFile(t, secret, "key")
	for _, test := range []struct {
		name      string
		component Component
		binary    string
		args      []string
	}{
		{"binary image", MCPServer, "/usr/sbin/zabbix_mcp_server", []string{"sh"}},
		{"web image", WebMySQL, "", []string{"-f"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := bootstrap.Environment{"ZBX_TLSCERT": "certificate"}
			called := false
			entry := WithService(test.component, test.binary, func(got bootstrap.Environment, args []string) error {
				called = true
				if got["ZBX_TLSCERT"] != "certificate" {
					t.Fatal("custom command environment was modified")
				}
				return nil
			})
			if err := entry(env, test.args); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("custom command was not forwarded")
			}
			if !bootstrap.RegularFile(secret) {
				t.Fatal("custom command removed a generated secret")
			}
		})
	}
}

func TestInitSecretWrappersResolveSelectedPlan(t *testing.T) {
	useSecretRoots(t)
	password := filepath.Join(t.TempDir(), "password")
	testutil.WriteFile(t, password, "secret")

	dbEnv := bootstrap.Environment{"MYSQL_PASSWORD_FILE": password}
	dbCalled := false
	db := WithDBInit(ServerMySQL, func(env bootstrap.Environment) error {
		dbCalled = true
		if env["MYSQL_PASSWORD"] != "secret" {
			t.Fatalf("database password=%q", env["MYSQL_PASSWORD"])
		}
		return nil
	})
	if err := db(dbEnv); err != nil {
		t.Fatal(err)
	}
	if !dbCalled {
		t.Fatal("database handler was not called")
	}

	historyEnv := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":               `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_0_PASSWORD_FILE": "missing",
		"ZBX_HISTORYPROVIDER_1":               `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_1_SCHEMA":        "{}",
		"ZBX_HISTORYPROVIDER_1_PASSWORD_FILE": password,
	}
	history := WithHistoryInit(ServerMySQL, func(env bootstrap.Environment) (int, error) {
		if env["ZBX_HISTORYPROVIDER_1_PASSWORD"] != "secret" {
			t.Fatal("history password was not resolved")
		}
		return 1, nil
	})
	if count, err := history(historyEnv); err != nil || count != 1 {
		t.Fatalf("history handler count=%d, error=%v", count, err)
	}
}

func TestTelemetryInitSkipsSecretsWithoutSchema(t *testing.T) {
	_, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "password"), "secret")
	env := bootstrap.Environment{
		"ZBX_TELEMETRYPROVIDER_0":               `{"provider":"clickhouse"}`,
		"ZBX_TELEMETRYPROVIDER_0_SCHEMA":        "  ",
		"ZBX_TELEMETRYPROVIDER_0_PASSWORD_FILE": "missing",
		"ZBX_VAULT":                             "HashiCorp",
		"VAULT_TOKEN_FILE":                      "missing",
	}
	telemetry := WithTelemetryInit(ProxySQLite, func(env bootstrap.Environment) (int, error) {
		if env["ZBX_TELEMETRYPROVIDER_0_PASSWORD"] == "secret" {
			return 1, nil
		}
		return 0, nil
	})
	if count, err := telemetry(env); err != nil || count != 0 {
		t.Fatalf("no schema: count=%d, error=%v", count, err)
	}
	env["ZBX_TELEMETRYPROVIDER_0_SCHEMA"] = "{}"
	env["ZBX_TELEMETRYPROVIDER_0_PASSWORD_FILE"] = "password"
	if count, err := telemetry(env); err != nil || count != 1 {
		t.Fatalf("schema: count=%d, error=%v", count, err)
	}
}

func TestTelemetryInitResolvesVaultOnlyWithPath(t *testing.T) {
	useSecretRoots(t)
	env := bootstrap.Environment{
		"ZBX_TELEMETRYPROVIDER_0":        `{"provider":"clickhouse","vault_path":""}`,
		"ZBX_TELEMETRYPROVIDER_0_SCHEMA": `{"create":true}`,
		"ZBX_VAULT":                      "HashiCorp",
		"VAULT_TOKEN_FILE":               "missing",
	}
	testutil.CheckError(t, Resolve(env, ServerMySQL, InitTelemetry), "")
	env["ZBX_TELEMETRYPROVIDER_0"] = `{'provider':'clickhouse','vault_path':'secret/telemetry'}`
	testutil.CheckError(t, Resolve(env, ServerMySQL, InitTelemetry), "VAULT_TOKEN_FILE")
}

func TestWebHistoryProviderValueSecretUsesProviderCategory(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(external, "providers", "history-0", "username"), "history-user")
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":               `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_0_USERNAME_FILE": "username",
		"ZBX_APM_CA_LOCATION":                 filepath.Join(t.TempDir(), "custom-ca"),
	}
	if err := Resolve(env, WebMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_HISTORYPROVIDER_0_USERNAME"] != "history-user" {
		t.Fatalf("history username=%q", env["ZBX_HISTORYPROVIDER_0_USERNAME"])
	}
}
