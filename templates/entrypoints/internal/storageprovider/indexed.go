// Package storageprovider configures history and telemetry storage for Zabbix images.
package storageprovider

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

// indexedNames returns consecutive provider names and checks that credentials
// are attached to a provider.
func indexedNames(env bootstrap.Environment, prefix string) ([]string, error) {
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

	names := make([]string, len(variables))
	for index, variable := range variables {
		names[index] = variable.Name
	}
	return names, nil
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
