package bootstrap

import (
	"path/filepath"
	"strings"
)

func prepareHistoryProviderTLSFiles(managed *managedSecrets, env Environment, files []fileSecretSpec) error {
	groups := []struct {
		suffix, location, category, extension string
	}{
		{suffix: "_SSL_CERT", location: "ZBX_SSLCERTLOCATION", category: "ssl/certs", extension: ".pem"},
		{suffix: "_SSL_KEY", location: "ZBX_SSLKEYLOCATION", category: "ssl/keys", extension: ".key"},
	}

	for _, group := range groups {
		var specs []fileSecretSpec
		for _, spec := range files {
			if strings.HasPrefix(spec.inline, "ZBX_HISTORYPROVIDER_") && strings.HasSuffix(spec.inline, group.suffix) && env[spec.file] != "" {
				specs = append(specs, spec)
			}
		}
		if len(specs) == 0 {
			continue
		}
		if err := prepareHistoryProviderFileGroup(managed, env, group.location, group.category, group.extension, specs); err != nil {
			return err
		}
	}
	return nil
}

func prepareHistoryProviderFileGroup(managed *managedSecrets, env Environment, location, category, extension string,
	specs []fileSecretSpec) error {
	sourceDir := env[location]
	targetDir := filepath.Join(internalSecretsRoot, filepath.FromSlash(category))
	extras := make([]secretFile, 0, len(specs))
	for _, spec := range specs {
		path := env[spec.file]
		extras = append(extras, secretFile{name: generatedProviderFileName(spec.file, path, extension), path: path})
	}
	if err := managed.prepareDirectory(sourceDir, targetDir, extras); err != nil {
		return err
	}

	for _, file := range vaultTLSFileDefinitions {
		if file.location != location || env[file.file] == "" {
			continue
		}
		relative, err := filepath.Rel(sourceDir, env[file.file])
		if err == nil && filepath.IsLocal(relative) {
			env[file.file] = filepath.Join(targetDir, relative)
		}
	}
	for i, spec := range specs {
		env[spec.file] = extras[i].name
	}
	env[location] = targetDir
	return nil
}
