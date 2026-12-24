package secrets

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func resolveSharedTLSDirectories(env bootstrap.Environment) error {
	for _, dir := range []struct{ name, subdir string }{
		{"ZBX_SSLCERTLOCATION", "certs"},
		{"ZBX_SSLKEYLOCATION", "keys"},
	} {
		current := filepath.Join(externalSecretsRoot, "ssl", dir.subdir)
		configured := env.ValueOrDefaultNonEmpty(dir.name, current)
		if filepath.Clean(configured) != current {
			continue
		}
		source, _, err := selectTLSDirectory(env, dir.name, configured, dir.subdir)
		if err != nil {
			return err
		}
		env[dir.name] = source
	}
	return nil
}

func selectTLSDirectory(env bootstrap.Environment, name, current, legacyName string) (string, map[string]string, error) {
	paths, err := directorySources(current)
	if err != nil || env["ZABBIX_USER_HOME_DIR"] == "" {
		return current, paths, err
	}
	legacy := filepath.Join(env["ZABBIX_USER_HOME_DIR"], "ssl", legacyName)
	old, err := directorySources(legacy)
	if err != nil || len(old) == 0 {
		return current, paths, err
	}
	if len(paths) != 0 {
		return "", nil, fmt.Errorf("%s: both %q and deprecated location %q contain files", name, current, legacy)
	}
	bootstrap.LogWarn("%s uses deprecated location %s. Please migrate to %s", name, legacy, current)
	return legacy, old, nil
}

func globalCASources(env bootstrap.Environment) (map[string]string, error) {
	if source := env["ZBX_SSLCALOCATION"]; source != "" {
		return directorySources(source)
	}
	_, paths, err := selectTLSDirectory(env, "ZBX_SSLCALOCATION", filepath.Join(externalSecretsRoot, "ssl", "ca"), "ssl_ca")
	return paths, err
}

func resolveGlobalCA(managed *managedSecrets, env bootstrap.Environment, files []fileSecretSpec) error {
	var extras []secretFile
	var historySpecs []fileSecretSpec
	for _, spec := range files {
		if !strings.HasPrefix(spec.inline, "ZBX_HISTORYPROVIDER_") || !strings.HasSuffix(spec.inline, "_SSL_CA") {
			continue
		}
		if path := env[spec.file]; path != "" {
			extras = append(extras, secretFile{
				name: generatedProviderCAFileName(spec.file, path),
				path: path,
			})
			historySpecs = append(historySpecs, spec)
		}
	}
	if env["ZBX_SSLCALOCATION"] != "" && len(extras) == 0 {
		return nil
	}

	paths, err := globalCASources(env)
	if err != nil {
		return err
	}
	if len(paths) == 0 && len(extras) == 0 {
		delete(env, "ZBX_SSLCALOCATION")
		return nil
	}
	target := filepath.Join("ssl", "ca")
	if err := prepareManagedCADir(managed, paths, target, extras); err != nil {
		return err
	}
	for _, spec := range historySpecs {
		delete(env, spec.file)
		delete(env, spec.inline+"LOCATION")
	}
	env["ZBX_SSLCALOCATION"] = filepath.Join(internalSecretsRoot, target)
	return nil
}

func resolveWebAPMCA(managed *managedSecrets, env bootstrap.Environment) error {
	if env["ZBX_APM_CA_LOCATION"] != "" {
		return nil
	}
	current := filepath.Join(externalSecretsRoot, "apm", "ca")
	paths, err := directorySources(current)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		delete(env, "ZBX_APM_CA_LOCATION")
		return nil
	}
	target := filepath.Join("apm", "ca")
	if err := prepareManagedCADir(managed, paths, target, nil); err != nil {
		return err
	}
	env["ZBX_APM_CA_LOCATION"] = filepath.Join(internalSecretsRoot, target)
	return nil
}

func resolveProviderCAs(managed *managedSecrets, env bootstrap.Environment, files []fileSecretSpec) error {
	for _, spec := range files {
		if !strings.HasPrefix(spec.inline, "ZBX_TELEMETRYPROVIDER_") || !strings.HasSuffix(spec.inline, "_SSL_CA") {
			continue
		}
		path := env[spec.file]
		if path == "" {
			continue
		}
		target := filepath.Join(filepath.FromSlash(spec.category), "ca")
		paths := map[string]string{generatedProviderCAFileName(spec.file, path): path}
		if err := prepareManagedCADir(managed, paths, target, nil); err != nil {
			return fmt.Errorf("%s: %w", spec.file, err)
		}
		env[spec.inline+"LOCATION"] = filepath.Join(internalSecretsRoot, target)
	}
	return nil
}

func prepareManagedCADir(managed *managedSecrets, paths map[string]string, target string, extras []secretFile) error {
	if err := managed.prepareDirectory(paths, target, extras); err != nil {
		return err
	}
	target = filepath.Join(internalSecretsRoot, target)
	if err := rehashDirectory(target); err != nil {
		return fmt.Errorf("rehash CA directory %q: %w", target, err)
	}
	return nil
}

func generatedProviderFileName(variable, path, defaultExtension string) string {
	extension := filepath.Ext(path)
	if extension == "" {
		extension = defaultExtension
	}
	return variable + extension
}

func generatedProviderCAFileName(variable, path string) string {
	extension := strings.ToLower(filepath.Ext(path))
	switch extension {
	case ".pem", ".crt", ".cer", ".crl":
	default:
		extension = ".pem"
	}
	return variable + extension
}
