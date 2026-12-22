package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

const allowedMethodsTemplate = "# AllowedAPIMethods=\n"

func newPrepareServiceFixture(t *testing.T) (bootstrap.Environment, string) {
	t.Helper()

	configDir := t.TempDir()
	templatePath := filepath.Join(configDir, allowedMethodsConfigFile)
	if err := os.WriteFile(templatePath, []byte(allowedMethodsTemplate), 0o644); err != nil {
		t.Fatal(err)
	}

	runtimePath := filepath.Join(t.TempDir(), allowedMethodsConfigFile)

	return bootstrap.Environment{"ZABBIX_CONF_DIR": configDir}, runtimePath
}

func TestPrepareService(t *testing.T) {
	env, runtimePath := newPrepareServiceFixture(t)
	templatePath := filepath.Join(env["ZABBIX_CONF_DIR"], allowedMethodsConfigFile)
	env["ZBX_ALLOWEDAPIMETHODS_0"] = "apiinfo.version"
	env["ZBX_ALLOWEDAPIMETHODS_1"] = "host.get"
	if err := prepareService(env, runtimePath); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(runtimePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(runtimePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("runtime security configuration mode = %o, want 600", info.Mode().Perm())
	}
	want := allowedMethodsTemplate +
		"AllowedAPIMethods=${ZBX_ALLOWEDAPIMETHODS_0}\n" +
		"AllowedAPIMethods=${ZBX_ALLOWEDAPIMETHODS_1}\n"
	if string(data) != want {
		t.Fatalf("runtime security configuration:\n%s\nwant:\n%s", data, want)
	}

	source, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(source) != allowedMethodsTemplate {
		t.Fatalf("security configuration template was modified: %q", source)
	}

	for _, name := range []string{"ZBX_ALLOWEDAPIMETHODS_0", "ZBX_ALLOWEDAPIMETHODS_1"} {
		if env[name] == "" {
			t.Fatalf("%s was removed from the service environment", name)
		}
	}
}

func TestPrepareServiceWithoutAllowedMethods(t *testing.T) {
	env, runtimePath := newPrepareServiceFixture(t)
	env["ZABBIX_CONF_DIR"] = "/nonexistent"

	if err := prepareService(env, runtimePath); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(runtimePath); !os.IsNotExist(err) {
		t.Fatalf("runtime configuration was created without allowed methods: %v", err)
	}
	if _, exists := env["ZABBIX_CONF_DIR"]; exists {
		t.Error("private environment was not cleared")
	}
}

func TestPrepareServiceRejectsIncompleteIndexes(t *testing.T) {
	env, runtimePath := newPrepareServiceFixture(t)
	env["ZBX_ALLOWEDAPIMETHODS_1"] = "host.get"

	err := prepareService(env, runtimePath)
	if err == nil || !strings.Contains(err.Error(), "index 0 is missing") {
		t.Fatalf("prepareService() error = %v, want missing index error", err)
	}
	if _, err := os.Stat(runtimePath); !os.IsNotExist(err) {
		t.Fatalf("invalid indexes created runtime configuration: %v", err)
	}
}

func TestPrepareServiceRejectsEmptyAllowedMethod(t *testing.T) {
	env, runtimePath := newPrepareServiceFixture(t)
	env["ZBX_ALLOWEDAPIMETHODS_0"] = ""

	err := prepareService(env, runtimePath)
	if err == nil || !strings.Contains(err.Error(), "ZBX_ALLOWEDAPIMETHODS_0 must not be empty") {
		t.Fatalf("prepareService() error = %v, want empty value error", err)
	}
	if _, err := os.Stat(runtimePath); !os.IsNotExist(err) {
		t.Fatalf("empty allowed method created runtime configuration: %v", err)
	}
}

func TestPrepareLicenseAcceptance(t *testing.T) {
	for _, test := range []struct {
		name      string
		version   string
		configDir string
		wantErr   bool
	}{
		{name: "environment version", version: " 2026-09-29 "},
		{name: "custom config directory", version: "2026-09-29", configDir: "/custom/etc"},
		{name: "version validation is delegated to Adapter", version: "another-version"},
		{name: "missing version", wantErr: true},
		{name: "blank version", version: " \t", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			command, err := prepareLicenseAcceptance(bootstrap.Environment{
				"ZBX_EULAVERSION": test.version,
				"ZABBIX_CONF_DIR": test.configDir,
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("prepareLicenseAcceptance() error = %v, wantErr = %v", err, test.wantErr)
			}
			if test.wantErr {
				return
			}
			configDir := test.configDir
			if configDir == "" {
				configDir = "/etc/zabbix"
			}
			want := []string{
				bridgeAdapterBinary, "-c", filepath.Join(configDir, "zabbix_bridge_adapter.conf"),
				"license", "accept", "--non-interactive", "--version", strings.TrimSpace(test.version),
			}
			if !slices.Equal(command, want) {
				t.Errorf("command = %q, want %q", command, want)
			}
		})
	}
}

func TestEntrypointRequiresVersionBeforePreparingConfiguration(t *testing.T) {
	err := entrypoint(bootstrap.Environment{}, []string{acceptLicenseCommand})
	if err == nil || !strings.Contains(err.Error(), "set ZBX_EULAVERSION") {
		t.Fatalf("entrypoint() error = %v, want explicit EULA version requirement", err)
	}
}

func TestAcceptLicenseSkipsAllowedMethods(t *testing.T) {
	env := bootstrap.Environment{
		"ZABBIX_CONF_DIR":         t.TempDir(),
		"ZBX_EULAVERSION":         "2026-09-29",
		"ZBX_ALLOWEDAPIMETHODS_1": "host.get",
	}
	if _, err := prepareLicenseAcceptance(env); err != nil {
		t.Fatal(err)
	}
	if _, exists := env["ZABBIX_CONF_DIR"]; exists {
		t.Error("private environment was not cleared")
	}
}

func TestAcceptLicenseRejectsExtraArguments(t *testing.T) {
	err := entrypoint(bootstrap.Environment{"ZBX_EULAVERSION": "2026-09-29"}, []string{acceptLicenseCommand, "--version", "another-version"})
	testutil.CheckError(t, err, "usage: accept-license")
}

func TestAcceptLicenseValidatesTLSInputs(t *testing.T) {
	env := bootstrap.Environment{
		"ZBX_EULAVERSION": "2026-09-29",
		"ZBX_TLSMODE":     "mtls",
		"ZBX_TLSCA":       "inline CA",
		"ZBX_TLSCAFILE":   "/etc/zabbix/ca.pem",
	}
	err := entrypoint(env, []string{acceptLicenseCommand})
	testutil.CheckError(t, err, "both variables ZBX_TLSCA and ZBX_TLSCAFILE are set")
}

func TestNativeLicenseCommandValidatesAllowedMethods(t *testing.T) {
	env := bootstrap.Environment{"ZBX_ALLOWEDAPIMETHODS_1": "host.get"}
	err := entrypoint(env, []string{bridgeAdapterBinary, "license", "show"})
	testutil.CheckError(t, err, "index 0 is missing")
}

func TestPrepareServiceWithReadOnlyConfig(t *testing.T) {
	env, runtimePath := newPrepareServiceFixture(t)
	env["ZBX_ALLOWEDAPIMETHODS_0"] = "host.get"
	configDir := env["ZABBIX_CONF_DIR"]
	templatePath := filepath.Join(configDir, allowedMethodsConfigFile)
	if err := os.Chmod(templatePath, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(configDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(configDir, 0o755); err != nil {
			t.Error(err)
		}
	})
	if err := prepareService(env, runtimePath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(runtimePath)
	want := allowedMethodsTemplate + "AllowedAPIMethods=${ZBX_ALLOWEDAPIMETHODS_0}\n"
	if err != nil || string(data) != want {
		t.Fatalf("runtime configuration = %q, error = %v", data, err)
	}
	entries, err := os.ReadDir(configDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != allowedMethodsConfigFile {
		t.Fatalf("configuration directory was modified: %v, error = %v", entries, err)
	}
	data, err = os.ReadFile(templatePath)
	if err != nil || string(data) != allowedMethodsTemplate {
		t.Errorf("configuration template was modified: %q, error = %v", data, err)
	}
}
