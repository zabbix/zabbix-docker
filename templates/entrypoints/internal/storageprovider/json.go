package storageprovider

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

// SecretDefinition maps a secret source suffix to a provider field.
type SecretDefinition struct {
	Suffix        string
	Field         string
	LocationField string
	File          bool
}

// SecretDefinitions lists the supported provider credentials and TLS inputs.
var SecretDefinitions = []SecretDefinition{
	{Suffix: "_USERNAME", Field: "username"},
	{Suffix: "_PASSWORD", Field: "password"},
	{Suffix: "_SSL_KEY_PASSWORD", Field: "ssl_key_password"},
	{Suffix: "_SSL_CERT", Field: "ssl_cert_file", File: true},
	{Suffix: "_SSL_KEY", Field: "ssl_key_file", File: true},
	{Suffix: "_SSL_CA", Field: "ssl_ca_file", LocationField: "ssl_ca_location", File: true},
}

// FileSuffix returns the environment suffix for a file containing the secret.
func (s SecretDefinition) FileSuffix() string {
	if s.File {
		return s.Suffix + "FILE"
	}
	return s.Suffix + "_FILE"
}

// decodeJSON decodes a provider object or list.
// Single quotes are accepted for compatibility with existing image configuration.
func decodeJSON(raw string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err == nil {
		return value, nil
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(raw, "'", `"`)), &value); err != nil {
		return nil, fmt.Errorf("invalid provider JSON: %w", err)
	}
	return value, nil
}

var tlsFiles = providerTLSFiles()

func providerTLSFiles() []string {
	var fields []string
	for _, secret := range SecretDefinitions {
		if secret.File && secret.LocationField == "" {
			fields = append(fields, secret.Field)
		}
	}
	return fields
}

func looksLikeJSONObject(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "{")
}

func decodeObject(raw string) (map[string]any, error) {
	value, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("invalid provider JSON")
	}
	return fields, nil
}

func decodeList(raw string) ([]map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	value, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}
	switch typed := value.(type) {
	case map[string]any:
		return []map[string]any{typed}, nil
	case []any:
		providers := make([]map[string]any, 0, len(typed))
		for index, item := range typed {
			fields, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("item %d must be an object", index)
			}
			providers = append(providers, fields)
		}
		return providers, nil
	default:
		return nil, errors.New("invalid provider JSON")
	}
}

func hasSecrets(env bootstrap.Environment, name string) bool {
	for _, secret := range SecretDefinitions {
		variable := name + secret.Suffix
		if !secret.File {
			if _, configured := env[variable]; configured {
				return true
			}
			continue
		}
		location := ""
		if secret.LocationField != "" {
			location = env[variable+"LOCATION"]
		}
		if env[variable] != "" || env[variable+"FILE"] != "" || location != "" {
			return true
		}
	}
	return false
}

// Separate credential variables override credentials in JSON.
func applySecrets(env bootstrap.Environment, name string, fields map[string]any) error {
	for _, secret := range SecretDefinitions {
		variable := name + secret.Suffix
		if !secret.File {
			if _, configured := env[variable]; configured {
				fields[secret.Field] = env[variable]
			}
			continue
		}
		fileVariable := name + secret.FileSuffix()
		field, value := secret.Field, env[fileVariable]
		if location := env[variable+"LOCATION"]; secret.LocationField != "" && location != "" {
			field, value = secret.LocationField, location
		}
		if value == "" {
			continue
		}
		if _, exists := fields[field]; exists {
			return fmt.Errorf("%s: %s cannot be combined with %s", name, field, fileVariable)
		}
		fields[field] = value
	}
	return nil
}

func deleteSecrets(env bootstrap.Environment, name string) {
	for _, secret := range SecretDefinitions {
		variable := name + secret.Suffix
		delete(env, variable)
		delete(env, name+secret.FileSuffix())
		if secret.File {
			delete(env, variable+"LOCATION")
		}
	}
}

func legacyTLSVariable(provider, field string, value any) (string, error) {
	if err := validateFilePath(value, field); err != nil {
		return "", fmt.Errorf("%s: %w", provider, err)
	}
	variable := provider + "_" + strings.ToUpper(strings.TrimSuffix(field, "_file")) + "FILE"
	bootstrap.LogWarn("%s field %s is deprecated; use %s", provider, field, variable)
	return variable, nil
}

func validateFilePath(value any, field string) error {
	name, ok := value.(string)
	if !ok || name == "" {
		return fmt.Errorf("%s must be a non-empty file path", field)
	}
	if strings.ContainsAny(name, "\\\r\n\x00") {
		return fmt.Errorf("%s contains an invalid path character", field)
	}
	if _, err := bootstrap.ResolveFile(name, ""); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}

func quoteOption(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func nativeOption(key string, value any) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.ContainsAny(typed, "\r\n") {
			return "", fmt.Errorf("%s contains a line break", key)
		}
		return key + "=" + quoteOption(typed), nil
	case float64:
		return key + "=" + strconv.FormatFloat(typed, 'f', -1, 64), nil
	case bool:
		if typed {
			return key + "=1", nil
		}
		return key + "=0", nil
	default:
		return "", fmt.Errorf("%s must be a string, number, or boolean", key)
	}
}
