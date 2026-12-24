package secrets

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestResolveExternalFile(t *testing.T) {
	external, _, _ := useSecretRoots(t)
	cert := filepath.Join(external, "ssl", "certs", "client.crt")
	testutil.WriteFile(t, cert, "certificate")

	got, err := ResolveExternalFile("ssl_cert_file", "client.crt", "ssl/certs")
	if err != nil {
		t.Fatal(err)
	}
	if got != cert {
		t.Fatalf("resolved path = %q, want %q", got, cert)
	}

	if _, err := ResolveExternalFile("ssl_cert_file", "missing.crt", "ssl/certs"); err == nil ||
		!strings.Contains(err.Error(), "was not found") {
		t.Fatalf("missing file error = %v", err)
	}
	if _, err := ResolveExternalFile("ssl_cert_file", "../client.crt", "ssl/certs"); err == nil {
		t.Fatal("escaping relative path was accepted")
	}
}
