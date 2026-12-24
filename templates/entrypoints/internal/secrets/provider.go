package secrets

import (
	"sort"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

// ProviderKind describes how a provider secret is represented after resolution.
type ProviderKind uint8

const (
	ProviderValue ProviderKind = iota
	ProviderFile
)

// ProviderDefinition maps a secret source suffix to a provider field.
type ProviderDefinition struct {
	Suffix        string
	Field         string
	LocationField string
	Kind          ProviderKind
}

var providerSecretDefinitions = []ProviderDefinition{
	{Suffix: "_USERNAME", Field: "username", Kind: ProviderValue},
	{Suffix: "_PASSWORD", Field: "password", Kind: ProviderValue},
	{Suffix: "_SSL_KEY_PASSWORD", Field: "ssl_key_password", Kind: ProviderValue},
	{Suffix: "_SSL_CERT", Field: "ssl_cert_file", Kind: ProviderFile},
	{Suffix: "_SSL_KEY", Field: "ssl_key_file", Kind: ProviderFile},
	{Suffix: "_SSL_CA", Field: "ssl_ca_file", LocationField: "ssl_ca_location", Kind: ProviderFile},
}

var providerSecretSuffixes, providerFileSecretSuffixes, providerLocationSuffixes = buildProviderSuffixes()

// ProviderDefinitions returns the provider secret registry.
func ProviderDefinitions() []ProviderDefinition {
	return append([]ProviderDefinition(nil), providerSecretDefinitions...)
}

// ProviderSuffixes returns normalized source and managed-output suffixes, longest first.
func ProviderSuffixes() []string {
	return append([]string(nil), providerSecretSuffixes...)
}

func configuredProviderSecretSource(env bootstrap.Environment, base string, includeFiles bool) string {
	for _, secret := range providerSecretDefinitions {
		if secret.Kind == ProviderFile && !includeFiles {
			continue
		}
		name := base + secret.Suffix
		if env[name] != "" {
			return name
		}
		fileSuffix := "FILE"
		if secret.Kind == ProviderValue {
			fileSuffix = "_FILE"
		}
		if env[name+fileSuffix] != "" {
			return name + fileSuffix
		}
	}
	return ""
}

func buildProviderSuffixes() (all, files, locations []string) {
	for _, secret := range providerSecretDefinitions {
		suffix := secret.Suffix
		if secret.Kind == ProviderValue {
			all = append(all, suffix, suffix+"_FILE")
			continue
		}
		files = append(files, suffix, suffix+"FILE")
		locations = append(locations, suffix+"LOCATION")
		if secret.LocationField != "" {
			files = append(files, suffix+"LOCATION")
		}
	}
	all = append(all, files...)
	sort.SliceStable(all, func(i, j int) bool { return len(all[i]) > len(all[j]) })
	return all, files, locations
}
