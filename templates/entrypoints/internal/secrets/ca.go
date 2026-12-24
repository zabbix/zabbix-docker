package secrets

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func resolveSharedTLSDirectories(env bootstrap.Environment) error {
	home := env["ZABBIX_USER_HOME_DIR"]
	for _, dir := range []tlsDirectory{sslCertDir, sslKeyDir} {
		category := filepath.FromSlash(dir.category)
		current := filepath.Join(externalSecretsRoot, category)
		env.SetDefaultNonEmpty(dir.location, current)
		if home == "" || filepath.Clean(env[dir.location]) != current {
			continue
		}
		legacy := filepath.Join(home, category)
		used, err := hasTLSFiles(legacy)
		if err != nil {
			return err
		}
		if !used {
			continue
		}
		conflict, err := hasTLSFiles(current)
		if err != nil {
			return err
		}
		if err := checkLegacyTLSDirectory(dir.location, current, legacy, conflict); err != nil {
			return err
		}
		env[dir.location] = legacy
	}
	return nil
}

func checkLegacyTLSDirectory(name, current, legacy string, conflict bool) error {
	if conflict {
		return fmt.Errorf("%s: both %q and deprecated location %q contain files", name, current, legacy)
	}
	bootstrap.LogWarn("%s uses deprecated location %s. Please migrate to %s", name, legacy, current)
	return nil
}

func globalCASources(env bootstrap.Environment) (map[string]string, error) {
	if source := env["ZBX_SSLCALOCATION"]; source != "" {
		return directorySources(source)
	}
	current := filepath.Join(externalSecretsRoot, "ssl", "ca")
	paths, err := directorySources(current)
	if err != nil || env["ZABBIX_USER_HOME_DIR"] == "" {
		return paths, err
	}
	legacy := filepath.Join(env["ZABBIX_USER_HOME_DIR"], "ssl", "ssl_ca")
	old, err := directorySources(legacy)
	if err != nil || len(old) == 0 {
		return paths, err
	}
	return old, checkLegacyTLSDirectory("ZBX_SSLCALOCATION", current, legacy, len(paths) != 0)
}

func resolveGlobalCA(managed *managedSecrets, env bootstrap.Environment, history []string) error {
	var extras []secretFile
	for _, base := range history {
		inline := base + "_SSL_CA"
		path := env[inline+"FILE"]
		if path != "" || env[inline] != "" {
			extras = append(extras, takeSource(env, inline, generatedProviderCAFileName(inline+"FILE", path)))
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

func resolveTelemetryCA(managed *managedSecrets, env bootstrap.Environment, spec fileSecretSpec) error {
	name := spec.fileName()
	path := env[name]
	if path == "" && env[spec.inline] == "" {
		return nil
	}
	target := filepath.Join(filepath.FromSlash(spec.category), "ca")
	file := takeSource(env, spec.inline, generatedProviderCAFileName(name, path))
	if err := prepareManagedCADir(managed, map[string]string{}, target, []secretFile{file}); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	env[spec.inline+"LOCATION"] = filepath.Join(internalSecretsRoot, target)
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
