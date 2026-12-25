package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestConfigureToolAccessRulesRestoresDefaults(t *testing.T) {
	templateDir := t.TempDir()
	templatePath := filepath.Join(templateDir, "tool_access.conf")
	runtimePath := filepath.Join(t.TempDir(), "tool_access.conf")
	defaults := "# Default rules\nDenyTool=item_get\nDenyTool=lld_get\n" +
		"DenyTool=interface_get\nDenyTool=macro_get\nDenyTool=history_get\n"
	if err := os.WriteFile(templatePath, []byte(defaults), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(templateDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(templateDir, 0o755) })

	steps := []struct {
		name string
		env  bootstrap.Environment
		want string
	}{
		{"no environment rules", bootstrap.Environment{}, defaults},
		{
			"environment overrides defaults",
			bootstrap.Environment{
				"ZBX_ALLOWTOOL_REGEXP_0": "^host_get$",
				"ZBX_DENYTOOL_1":         "*",
			},
			"# Default rules\n\nAllowToolRegexp=${ZBX_ALLOWTOOL_REGEXP_0}\nDenyTool=${ZBX_DENYTOOL_1}\n",
		},
		{"removed environment rules", bootstrap.Environment{}, defaults},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			if err := ConfigureToolAccessRules(step.env, templatePath, runtimePath); err != nil {
				t.Fatal(err)
			}
			data := testutil.ReadFile(t, runtimePath)
			if data != step.want {
				t.Fatalf("runtime rules:\n%s\nwant:\n%s", data, step.want)
			}
			data = testutil.ReadFile(t, templatePath)
			if data != defaults {
				t.Fatalf("template was changed:\n%s", data)
			}
		})
	}
}

func TestConfigureToolAccessRulesRejectsInvalidVariables(t *testing.T) {
	dir := t.TempDir()
	templatePath := filepath.Join(dir, "template.conf")
	runtimePath := filepath.Join(dir, "runtime.conf")
	const template = "DenyTool=*\n"
	const runtime = "AllowTool=host_get\nDenyTool=*\n"
	testutil.WriteFile(t, templatePath, template)
	testutil.WriteFile(t, runtimePath, runtime)

	for _, test := range []struct {
		name string
		env  bootstrap.Environment
		want string
	}{
		{"misspelled regexp prefix", bootstrap.Environment{"ZBX_DENYTOOL_REGEX_0": ".*"}, "invalid indexed variable ZBX_DENYTOOL_REGEX_0"},
		{"unindexed regexp", bootstrap.Environment{"ZBX_ALLOWTOOL_REGEXP": ".*"}, "ZBX_ALLOWTOOL_REGEXP is not supported"},
		{"duplicate index", bootstrap.Environment{"ZBX_ALLOWTOOL_0": "host_get", "ZBX_DENYTOOL_0": "*"}, "index 0 is used by both"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := ConfigureToolAccessRules(test.env, templatePath, runtimePath)
			testutil.CheckError(t, err, test.want)
			if got := testutil.ReadFile(t, templatePath); got != template {
				t.Errorf("template changed after invalid input: %q", got)
			}
			if got := testutil.ReadFile(t, runtimePath); got != runtime {
				t.Errorf("runtime rules changed after invalid input: %q", got)
			}
		})
	}
}
