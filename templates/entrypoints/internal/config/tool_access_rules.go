package config

import "github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"

var toolAccessRuleParamByPrefix = map[string]string{
	"ZBX_ALLOWTOOL":        "AllowTool",
	"ZBX_DENYTOOL":         "DenyTool",
	"ZBX_ALLOWTOOL_REGEXP": "AllowToolRegexp",
	"ZBX_DENYTOOL_REGEXP":  "DenyToolRegexp",
}

// ConfigureToolAccessRules restores the runtime file from the read-only template
// and replaces its tool access rules only when indexed environment rules are set.
func ConfigureToolAccessRules(env bootstrap.Environment, templatePath, runtimePath string) error {
	rules, err := collectIndexedParams(env, toolAccessRuleParamByPrefix, true)
	if err != nil {
		return err
	}

	if err := CopyTemplate(templatePath, runtimePath, 0o644); err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	return replaceIndexedParamsAtEnd(runtimePath, toolAccessRuleParamByPrefix, rules)
}
