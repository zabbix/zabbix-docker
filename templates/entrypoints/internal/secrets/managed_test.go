package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestResolveSecretsClearsManagedDirectoryWithoutProviders(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(internal, ".secret-old"), "old")
	testutil.WriteFile(t, filepath.Join(internal, "providers", "history-3", "client.key"), "old")

	testutil.WriteFile(t, filepath.Join(internal, "ssl", "ca", "stale.pem"), "old")
	env := bootstrap.Environment{}
	if err := Resolve(env, ServerMySQL, Service); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_SSLCALOCATION"] != "" {
		t.Fatalf("unexpected CA location %q", env["ZBX_SSLCALOCATION"])
	}
	entries, err := os.ReadDir(internal)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("stale entries in managed directory: %v", entries)
	}
}

func TestInitPreservesServiceSecrets(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	key := filepath.Join(internal, "tls", "ZBX_TLSKEYFILE")
	testutil.WriteFile(t, key, "service key")
	for _, command := range []Command{InitDB, InitHistory, InitTelemetry} {
		if err := Resolve(bootstrap.Environment{}, ServerMySQL, command); err != nil {
			t.Fatal(err)
		}
		if testutil.ReadFile(t, key) != "service key" {
			t.Fatalf("%s changed the service key", command)
		}
	}
}

func TestAcceptLicenseResolvesTLSWithoutClearingServiceSecrets(t *testing.T) {
	_, internal, _ := useSecretRoots(t)
	key := filepath.Join(internal, "tls", "ZBX_TLSKEYFILE")
	testutil.WriteFile(t, key, "service key")
	env := bootstrap.Environment{"ZBX_TLSMODE": "tls", "ZBX_TLSCERT": "certificate"}
	if err := Resolve(env, Bridge, AcceptLicense); err != nil {
		t.Fatal(err)
	}
	if testutil.ReadFile(t, key) != "service key" || testutil.ReadFile(t, env["ZBX_TLSCERTFILE"]) != "certificate" {
		t.Fatal("unexpected Bridge Adapter TLS files")
	}
}

func TestResolveSecretsWithExternalValueDoesNotCreateManagedRoot(t *testing.T) {
	_, _, standard := useSecretRoots(t)
	testutil.WriteFile(t, filepath.Join(standard, "password"), "secret")

	env := bootstrap.Environment{
		"ZABBIX_USER_HOME_DIR": t.TempDir(),
		"MYSQL_PASSWORD_FILE":  "password",
	}
	if err := Resolve(env, ServerMySQL, InitDB); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(internalSecretsRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("external-only resolution created managed root: %v", err)
	}
}
