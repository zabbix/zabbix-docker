// Package storageprovider configures history and telemetry storage for Zabbix images.
package storageprovider

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

// IndexedVariables checks provider indices, the family limit and credential ownership.
func (p *Parameter) IndexedVariables(env bootstrap.Environment) ([]bootstrap.IndexedVariable, error) {
	prefix := p.Prefix
	providerEnv := make(bootstrap.Environment)
	for name, value := range env {
		if name != prefix && !strings.HasPrefix(name, prefix+"_") {
			continue
		}
		base, found := strings.CutSuffix(name, schemaSuffix)
		if !found {
			base, found = credentialBase(name)
		}
		if found {
			if value != "" && env[base] == "" {
				return nil, fmt.Errorf("%s requires a matching JSON provider %s", name, base)
			}
			continue
		}
		providerEnv[name] = value
	}

	variables, err := bootstrap.CollectIndexed(providerEnv, []string{prefix}, true)
	if err != nil {
		return nil, err
	}

	if p.maxProviders != 0 && len(variables) > p.maxProviders {
		return nil, fmt.Errorf("%s is not supported; use %s", bootstrap.IndexedName(prefix, p.maxProviders),
			bootstrap.IndexedName(prefix, 0))
	}
	return variables, nil
}

// Match the longest suffix first: _PASSWORD also matches _SSL_KEY_PASSWORD.
var secretSuffixes = func() []string {
	var suffixes []string
	for _, secret := range SecretDefinitions {
		suffixes = append(suffixes, secret.Suffix, secret.FileSuffix())
		if secret.LocationField != "" {
			suffixes = append(suffixes, secret.Suffix+"LOCATION")
		}
	}
	sort.Slice(suffixes, func(i, j int) bool { return len(suffixes[i]) > len(suffixes[j]) })
	return suffixes
}()

func credentialBase(name string) (string, bool) {
	for _, suffix := range secretSuffixes {
		if base, found := strings.CutSuffix(name, suffix); found {
			return base, true
		}
	}
	return name, false
}
