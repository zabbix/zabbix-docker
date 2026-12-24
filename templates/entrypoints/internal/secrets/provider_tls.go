package secrets

import (
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

type historyTLSGroup struct {
	suffix, location, category, extension string
}

func prepareHistoryProviderTLSFiles(managed *managedSecrets, env bootstrap.Environment, files []fileSecretSpec) error {
	groups := []historyTLSGroup{
		{suffix: "_SSL_CERT", location: "ZBX_SSLCERTLOCATION", category: "ssl/certs", extension: ".pem"},
		{suffix: "_SSL_KEY", location: "ZBX_SSLKEYLOCATION", category: "ssl/keys", extension: ".key"},
	}

	for _, group := range groups {
		var specs []fileSecretSpec
		var sharedFile string
		for _, spec := range files {
			if env[spec.file] == "" {
				continue
			}
			if spec.location == group.location {
				sharedFile = spec.file
			}
			if strings.HasPrefix(spec.inline, "ZBX_HISTORYPROVIDER_") && strings.HasSuffix(spec.inline, group.suffix) {
				specs = append(specs, spec)
			}
		}
		if len(specs) == 0 {
			continue
		}
		if err := prepareHistoryProviderFileGroup(managed, env, group, sharedFile, specs); err != nil {
			return err
		}
	}
	return nil
}

func prepareHistoryProviderFileGroup(managed *managedSecrets, env bootstrap.Environment, group historyTLSGroup,
	sharedFile string, specs []fileSecretSpec) error {
	sourceDir := env[group.location]
	paths, err := directorySources(sourceDir)
	if err != nil {
		return err
	}
	target := filepath.FromSlash(group.category)
	targetDir := filepath.Join(internalSecretsRoot, target)
	extras := make([]secretFile, 0, len(specs))
	for _, spec := range specs {
		path := env[spec.file]
		extras = append(extras, secretFile{name: generatedProviderFileName(spec.file, path, group.extension), path: path})
	}

	var relative string
	if sharedFile != "" {
		relative, err = relativeTLSFile(env, sharedFile, group.location)
		if err != nil {
			return err
		}
		paths[relative] = env[sharedFile]
	}
	if err := managed.prepareDirectory(paths, target, extras); err != nil {
		return err
	}
	if sharedFile != "" {
		env[sharedFile] = filepath.Join(targetDir, relative)
	}
	for i, spec := range specs {
		env[spec.file] = extras[i].name
	}
	env[group.location] = targetDir
	return nil
}
