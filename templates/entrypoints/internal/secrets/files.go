package secrets

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func normalizeSecretAlias(env bootstrap.Environment, alias secretAlias) error {
	legacy := env[alias.legacy]
	canonical := env[alias.canonical]
	delete(env, alias.legacy)
	if legacy == "" {
		return nil
	}
	if canonical != "" {
		if legacy != canonical {
			return fmt.Errorf("%s and %s specify different values; remove deprecated variable %s",
				alias.legacy, alias.canonical, alias.legacy)
		}
		bootstrap.LogWarn("%s is deprecated and ignored because %s is set to the same value", alias.legacy, alias.canonical)
		return nil
	}
	env[alias.canonical] = legacy
	bootstrap.LogWarn("%s is deprecated; use %s", alias.legacy, alias.canonical)
	return nil
}

func resolveFileSecret(managed *managedSecrets, env bootstrap.Environment, spec fileSecretSpec) error {
	fileName := spec.fileName()
	inline := env[spec.inline]
	path := env[fileName]
	if !spec.active || (inline == "" && path == "") {
		delete(env, spec.inline)
		delete(env, fileName)
		return nil
	}
	if inline != "" && path != "" {
		return fmt.Errorf("both variables %s and %s are set (but are exclusive)", spec.inline, fileName)
	}

	if spec.grouped && inline != "" {
		return nil
	}
	delete(env, spec.inline)
	if inline != "" {
		managedPath := filepath.Join(filepath.FromSlash(spec.category), fileName)
		if err := managed.writeSecret(managedPath, []byte(inline)); err != nil {
			return fmt.Errorf("write %s: %w", fileName, err)
		}
		env[fileName] = filepath.Join(internalSecretsRoot, managedPath)
		return nil
	}

	base := filepath.Join(externalSecretsRoot, filepath.FromSlash(spec.category))
	if spec.location != "" {
		base = env.ValueOrDefaultNonEmpty(spec.location, base)
	}
	resolved, err := locateSecret(fileName, path, base, spec.category == "database", spec.legacyDir)
	if err != nil {
		return err
	}
	env[fileName] = resolved
	return nil
}

func resolveValueSecret(env bootstrap.Environment, spec valueSecretSpec) error {
	fileName := spec.name + "_FILE"
	value := env[spec.name]
	path := env[fileName]
	delete(env, fileName)
	if !spec.active || (value == "" && path == "") {
		delete(env, spec.name)
		return nil
	}
	if value != "" && path != "" {
		return fmt.Errorf("both variables %s and %s are set (but are exclusive)", spec.name, fileName)
	}
	if path == "" {
		return nil
	}

	resolved, err := locateSecret(fileName, path, filepath.Join(externalSecretsRoot, filepath.FromSlash(spec.category)), true, "")
	if err != nil {
		return err
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Errorf("%s: read secret file %q: %w", fileName, resolved, err)
	}
	env[spec.name] = strings.TrimRight(string(data), "\r\n")
	return nil
}

func locateSecret(variable, path, newBase string, standard bool, legacyDir string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}

	first, second := newBase, legacyDir
	if standard {
		first, second = dockerSecretsRoot, newBase
	}
	primary := filepath.Join(first, path)
	primaryExists, err := regularFileWithin(first, path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", variable, err)
	}
	if second == "" {
		if primaryExists {
			return primary, nil
		}
		return "", fmt.Errorf("%s: secret file %q was not found (checked %q)", variable, path, primary)
	}

	alternate := filepath.Join(second, path)
	alternateExists, err := regularFileWithin(second, path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", variable, err)
	}
	if primaryExists && alternateExists {
		if !standard {
			return "", fmt.Errorf("%s: secret file exists in both %q and deprecated location %q", variable, primary, alternate)
		}
		bootstrap.LogWarn("%s exists in both %s and %s; using standard Docker secret %s", variable, primary, alternate, primary)
	}
	if primaryExists {
		return primary, nil
	}
	if !alternateExists {
		return "", fmt.Errorf("%s: secret file %q was not found (checked %q and %q)", variable, path, primary, alternate)
	}
	if !standard {
		bootstrap.LogWarn("%s resolved from deprecated location %s. Please migrate to %s", variable, alternate, primary)
	}
	return alternate, nil
}

// ResolveExternalFile resolves a file secret from the current external
// secrets hierarchy. Relative paths must name an existing regular file within
// the requested category; absolute paths are preserved as user-managed paths.
func ResolveExternalFile(variable, path, category string) (string, error) {
	return locateSecret(variable, path, filepath.Join(externalSecretsRoot, filepath.FromSlash(category)), false, "")
}

func prepareVaultTLSFiles(managed *managedSecrets, env bootstrap.Environment) error {
	for _, file := range sharedTLSFiles {
		if err := prepareVaultTLSFile(managed, env, file.vault+"FILE", file.location, file.category); err != nil {
			return err
		}
	}
	return nil
}

func prepareVaultTLSFile(managed *managedSecrets, env bootstrap.Environment, fileName, locationName, category string) error {
	path := env[fileName]
	if path == "" {
		return nil
	}

	location := env[locationName]
	if _, err := relativeTLSFile(env, fileName, locationName); err == nil {
		return nil
	}

	paths, err := tlsDirectorySources(location)
	if err != nil {
		return err
	}
	target := filepath.FromSlash(category)
	extras := []secretFile{{name: fileName, path: path}}
	if err := managed.prepareDirectory(paths, target, extras); err != nil {
		return fmt.Errorf("%s: %w", fileName, err)
	}

	env[locationName] = filepath.Join(internalSecretsRoot, target)
	env[fileName] = filepath.Join(env[locationName], fileName)
	return nil
}

func relativeTLSFile(env bootstrap.Environment, file, location string) (string, error) {
	relative, err := filepath.Rel(env[location], env[file])
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("%s path %q is outside %s %q", file, env[file], location, env[location])
	}
	return relative, nil
}

// SetVaultTLSFileNames converts resolved paths to the file names expected by
// the native server and proxy configuration.
func SetVaultTLSFileNames(env bootstrap.Environment) error {
	for _, file := range sharedTLSFiles {
		name := file.vault + "FILE"
		if env[name] == "" {
			continue
		}
		relative, err := relativeTLSFile(env, name, file.location)
		if err != nil {
			return err
		}
		env[name] = filepath.ToSlash(relative)
	}
	return nil
}

type secretFile struct {
	name   string
	path   string
	inline string
}

func takeSource(env bootstrap.Environment, inline, name string) secretFile {
	file := secretFile{name: name, path: env[inline+"FILE"], inline: env[inline]}
	delete(env, inline)
	delete(env, inline+"FILE")
	return file
}

func (managed *managedSecrets) prepareDirectory(paths map[string]string, target string, extras []secretFile) error {
	for _, file := range extras {
		if previous, exists := paths[file.name]; exists {
			return fmt.Errorf("generated secret %q conflicts with %q", file.name, previous)
		}
		if file.inline == "" {
			paths[file.name] = file.path
			continue
		}
		if err := managed.writeSecret(filepath.Join(target, file.name), []byte(file.inline)); err != nil {
			return fmt.Errorf("write %s: %w", file.name, err)
		}
	}
	for name, path := range paths {
		destination := filepath.Join(target, name)
		if path == filepath.Join(internalSecretsRoot, destination) && bootstrap.RegularFile(path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read secret file %q: %w", path, err)
		}
		if err := managed.writeSecret(destination, data); err != nil {
			return err
		}
	}
	return nil
}

func hasTLSFiles(dir string) (bool, error) {
	var found bool
	err := walkTLSFiles(dir, func(string) error {
		found = true
		return fs.SkipAll
	})
	return found, err
}

func tlsDirectorySources(dir string) (map[string]string, error) {
	paths := make(map[string]string)
	err := walkTLSFiles(dir, func(name string) error {
		paths[name] = filepath.Join(dir, name)
		return nil
	})
	return paths, err
}

func walkTLSFiles(dir string, visit func(string) error) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read secret directory %q: %w", dir, err)
	}
	defer root.Close()

	// Kubernetes projects top-level entries as symlinks, including directories.
	// Walk the active snapshot once, without following arbitrary directory links.
	start := "."
	if _, err := root.Readlink("..data"); err == nil {
		start = "..data"
	}
	err = fs.WalkDir(root.FS(), start, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != start && (path == "lost+found" || strings.HasPrefix(entry.Name(), "..")) {
			return fs.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		name := filepath.FromSlash(strings.TrimPrefix(path, start+"/"))
		regular, err := regularFileWithin(dir, name)
		if err != nil || !regular {
			return err
		}
		return visit(name)
	})
	if err != nil {
		return fmt.Errorf("read secret directory %q: %w", dir, err)
	}
	return nil
}

func directorySources(source string) (map[string]string, error) {
	paths := make(map[string]string)
	if source == "" {
		return paths, nil
	}

	entries, err := os.ReadDir(source)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read secret directory %q: %w", source, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		regular, err := regularFileWithin(source, name)
		if err != nil {
			return nil, err
		}
		if regular {
			paths[name] = filepath.Join(source, name)
		}
	}
	return paths, nil
}

func (managed *managedSecrets) writeSecret(relative string, data []byte) error {
	root, err := managed.openWritable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(relative)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return writableSecretDirError(filepath.Join(internalSecretsRoot, dir), err)
	}
	if err := root.Chmod(dir, 0o700); err != nil {
		return writableSecretDirError(filepath.Join(internalSecretsRoot, dir), err)
	}
	temporaryName, temporary, err := createManagedTemp(root, dir)
	if err != nil {
		return writableSecretDirError(filepath.Join(internalSecretsRoot, dir), err)
	}
	defer root.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return root.Rename(temporaryName, relative)
}

func createManagedTemp(root *os.Root, directory string) (string, *os.File, error) {
	for range 10 {
		var token [8]byte
		if _, err := rand.Read(token[:]); err != nil {
			return "", nil, err
		}
		name := filepath.Join(directory, fmt.Sprintf(".secret-%x", token))
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return name, file, err
	}
	return "", nil, errors.New("cannot allocate a unique temporary secret file")
}

type managedSecrets struct {
	root *os.Root
}

func (managed *managedSecrets) open(create bool) (*os.Root, error) {
	if managed.root != nil {
		return managed.root, nil
	}
	if create {
		if err := os.MkdirAll(internalSecretsRoot, 0o700); err != nil {
			return nil, writableSecretDirError(internalSecretsRoot, err)
		}
	}
	info, err := os.Lstat(internalSecretsRoot)
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, nil
	}
	if err != nil {
		return nil, writableSecretDirError(internalSecretsRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("generated secret root %q must be a real directory", internalSecretsRoot)
	}
	root, err := os.OpenRoot(internalSecretsRoot)
	if err != nil {
		return nil, writableSecretDirError(internalSecretsRoot, err)
	}
	managed.root = root
	return root, nil
}

func (managed *managedSecrets) openExisting() (*os.Root, error) {
	return managed.open(false)
}

func (managed *managedSecrets) openWritable() (*os.Root, error) {
	return managed.open(true)
}

func (managed *managedSecrets) close() {
	if managed.root != nil {
		managed.root.Close()
		managed.root = nil
	}
}

func writableSecretDirError(dir string, err error) error {
	return fmt.Errorf("prepare generated secret directory %q: %w; mount a writable tmpfs at %s", dir, err, internalSecretsRoot)
}

func (managed *managedSecrets) clear() error {
	root, err := managed.openExisting()
	if err != nil || root == nil {
		return err
	}

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("read generated secret directory %q: %w", internalSecretsRoot, err)
	}
	for _, entry := range entries {
		if err := root.RemoveAll(entry.Name()); err != nil {
			return fmt.Errorf("remove stale generated path %q: %w", entry.Name(), err)
		}
	}
	return nil
}

func regularFileWithin(base, relative string) (bool, error) {
	if !filepath.IsLocal(relative) {
		return false, fmt.Errorf("relative path %q escapes %q", relative, base)
	}
	candidate := filepath.Join(base, relative)
	info, err := os.Stat(candidate)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("access secret file %q: %w", candidate, err)
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}

	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false, fmt.Errorf("resolve secret directory %q: %w", base, err)
	}
	resolvedCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return false, fmt.Errorf("resolve secret file %q: %w", candidate, err)
	}
	relativeResolved, err := filepath.Rel(resolvedBase, resolvedCandidate)
	if err != nil || !filepath.IsLocal(relativeResolved) {
		return false, fmt.Errorf("secret file %q resolves outside %q", candidate, base)
	}
	return true, nil
}
