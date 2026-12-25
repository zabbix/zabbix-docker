//go:build !windows

package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestRunExecutesHooksInOrder(t *testing.T) {
	configDir := t.TempDir()
	directory := filepath.Join(configDir, directoryName)
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	output := filepath.Join(configDir, "output")
	for name, content := range map[string]string{
		"20-second.sh": "printf 'second:%s\\n' \"$ZABBIX_CONF_DIR\" >> \"$HOOK_OUTPUT\"\n",
		"10-first.sh":  "printf 'first:%s\\n' \"$ZABBIX_CONF_DIR\" >> \"$HOOK_OUTPUT\"\n",
		"30-ignored":   "exit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	env := bootstrap.Environment{
		"ZABBIX_CONF_DIR": configDir,
		"HOOK_OUTPUT":     output,
	}
	if err := Run(env); err != nil {
		t.Fatal(err)
	}

	data := testutil.ReadFile(t, output)
	if got, want := data, "first:"+configDir+"\nsecond:"+configDir+"\n"; got != want {
		t.Fatalf("hook output = %q, want %q", got, want)
	}
}

func TestRunReturnsHookFailure(t *testing.T) {
	configDir := t.TempDir()
	directory := filepath.Join(configDir, directoryName)
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(directory, "10-fail.sh")
	if err := os.WriteFile(path, []byte("exit 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Run(bootstrap.Environment{"ZABBIX_CONF_DIR": configDir})
	if err == nil || !strings.Contains(err.Error(), "10-fail.sh") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunIgnoresMissingDirectory(t *testing.T) {
	err := Run(bootstrap.Environment{"ZABBIX_CONF_DIR": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
}
