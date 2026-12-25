package storageprovider

import (
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func TestIndexedVariablesIgnoresEmptyCredentialVariables(t *testing.T) {
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":          `{"provider":"clickhouse"}`,
		"ZBX_HISTORYPROVIDER_0_USERNAME": "",
		"ZBX_HISTORYPROVIDER_0_PASSWORD": "",
	}
	variables, err := History.IndexedVariables(env)
	if err != nil {
		t.Fatal(err)
	}
	if len(variables) != 1 || variables[0].Name != "ZBX_HISTORYPROVIDER_0" {
		t.Fatalf("unexpected variables: %#v", variables)
	}
}

func TestIndexedVariablesRejectsNonEmptyOrphanCredential(t *testing.T) {
	for _, variable := range []string{
		"ZBX_HISTORYPROVIDER_0_PASSWORD",
		"ZBX_HISTORYPROVIDER_0_USERNAME_FILE",
		"ZBX_HISTORYPROVIDER_0_SSL_CALOCATION",
	} {
		t.Run(variable, func(t *testing.T) {
			_, err := History.IndexedVariables(bootstrap.Environment{variable: "secret"})
			if err == nil || !strings.Contains(err.Error(), "matching JSON provider") {
				t.Fatalf("IndexedVariables() error = %v", err)
			}
		})
	}
}

func TestIndexedTelemetryVariablesIncludeSSLKeyPassword(t *testing.T) {
	env := bootstrap.Environment{
		"ZBX_TELEMETRYPROVIDER_0":                  `{"provider":"clickhouse"}`,
		"ZBX_TELEMETRYPROVIDER_0_SSL_KEY_PASSWORD": "secret",
	}
	variables, err := Telemetry.IndexedVariables(env)
	if err != nil {
		t.Fatal(err)
	}
	if len(variables) != 1 || variables[0].Name != "ZBX_TELEMETRYPROVIDER_0" {
		t.Fatalf("unexpected variables: %#v", variables)
	}
}

func TestCredentialBaseRecognizesOnlyCALocation(t *testing.T) {
	for _, suffix := range []string{"_SSL_CERTLOCATION", "_SSL_KEYLOCATION"} {
		if _, found := credentialBase("ZBX_HISTORYPROVIDER_0" + suffix); found {
			t.Errorf("credentialBase() accepted unsupported suffix %s", suffix)
		}
	}
	if base, found := credentialBase("ZBX_HISTORYPROVIDER_0_SSL_CALOCATION"); !found || base != "ZBX_HISTORYPROVIDER_0" {
		t.Fatalf("credentialBase() = %q, %t", base, found)
	}
}
