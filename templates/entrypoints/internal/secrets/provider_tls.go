package secrets

import (
	"cmp"
	"path/filepath"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func prepareSharedTLSFiles(managed *managedSecrets, env bootstrap.Environment, history []string, command Command) error {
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
		vaultFile := group.vault + "FILE"
		if command != Service || env[vaultFile] == "" {
			vaultFile = ""
		}
		if err := prepareSharedTLSDirectory(managed, env, group.tlsDirectory, vaultFile, extras); err != nil {
			return err
		}
	}
	return nil
}

func prepareSharedTLSDirectory(managed *managedSecrets, env bootstrap.Environment, group tlsDirectory,
	vaultFile string, extras []secretFile) error {
	var relative string
	if vaultFile != "" {
		var err error
		relative, err = relativeTLSFile(env, vaultFile, group.location)
		if err != nil {
			extras = append(extras, secretFile{name: vaultFile, path: env[vaultFile]})
		}
	}
	if len(extras) == 0 {
		return nil
	}

	paths, err := tlsDirectorySources(env[group.location])
	if err != nil {
		return err
	}
	if relative != "" {
		paths[relative] = env[vaultFile]
	}
	target := filepath.FromSlash(group.category)
	if err := managed.prepareDirectory(paths, target, extras); err != nil {
		return err
	}
	env[group.location] = filepath.Join(internalSecretsRoot, target)
	if vaultFile != "" {
		env[vaultFile] = filepath.Join(env[group.location], cmp.Or(relative, vaultFile))
	}
	return nil
}
