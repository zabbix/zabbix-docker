//go:build !windows

package secrets

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestChownGeneratedSecretTreeSkipsSymlinks(t *testing.T) {
	directory := t.TempDir()
	testutil.WriteFile(t, filepath.Join(directory, "providers", "telemetry-0", "password"), "secret")
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), filepath.Join(directory, "dangling")); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := chownGeneratedSecretTree(root, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
}
