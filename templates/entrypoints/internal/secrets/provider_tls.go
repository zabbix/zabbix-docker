package secrets

import (
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func prepareHistoryProviderTLSFiles(managed *managedSecrets, env bootstrap.Environment, history []string, command Command) error {
	for _, group := range sharedTLSFiles {
		var extras []secretFile
		for _, base := range history {
			inline := base + group.historySuffix
			variable := inline + "FILE"
			path := env[variable]
			if path == "" && env[inline] == "" {
				continue
			}
			name := generatedProviderFileName(variable, path, group.extension)
			extras = append(extras, takeSource(env, inline, name))
			env[variable] = name
		}
		if len(extras) == 0 {
			continue
		}
		sharedFile := group.vault + "FILE"
		if command != Service || env[sharedFile] == "" {
			sharedFile = ""
		}
		if err := prepareHistoryProviderFileGroup(managed, env, group.tlsDirectory, sharedFile, extras); err != nil {
			return err
		}
	}
	return nil
}

func prepareHistoryProviderFileGroup(managed *managedSecrets, env bootstrap.Environment, group tlsDirectory,
	sharedFile string, extras []secretFile) error {
	sourceDir := env[group.location]
	paths, err := tlsDirectorySources(sourceDir)
	if err != nil {
		return err
	}
	target := filepath.FromSlash(group.category)
	targetDir := filepath.Join(internalSecretsRoot, target)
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
	env[group.location] = targetDir
	return nil
}
