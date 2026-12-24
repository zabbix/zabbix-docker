package secrets

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestTLSDirectorySkipsOnlyRootLostAndFound(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "lost+found", "recovered.pem"), "recovered")
	nested := filepath.Join("team", "lost+found", "client.pem")
	testutil.WriteFile(t, filepath.Join(dir, nested), "certificate")

	paths, err := tlsDirectorySources(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[nested] != filepath.Join(dir, nested) {
		t.Fatalf("unexpected TLS files: %v", paths)
	}
}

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
