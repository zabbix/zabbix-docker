package storageprovider

import (
	"fmt"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

const schemaSuffix = "_SCHEMA"

// ProviderConfig contains a decoded provider and its schema options.
type ProviderConfig struct {
	Name, Provider, SchemaOptions string
	Fields                        map[string]any
	ValueTypes                    []string
	definition                    providerDefinition
}

// Configuration caches decoded providers so preparation and rendering resolve secrets once.
type Configuration struct {
	Variables []bootstrap.IndexedVariable
	env       bootstrap.Environment
	param     *Parameter
	decoded   map[string]ProviderConfig
}

// NewConfiguration validates provider indices. JSON and secrets are decoded on demand.
func NewConfiguration(env bootstrap.Environment, param *Parameter) (*Configuration, error) {
	variables, err := param.IndexedVariables(env)
	if err != nil {
		return nil, err
	}
	return &Configuration{env: env, param: param, Variables: variables, decoded: make(map[string]ProviderConfig)}, nil
}

// HasSchema reports whether the provider participates in schema initialization.
func HasSchema(env bootstrap.Environment, name string) bool {
	return strings.TrimSpace(env[name+schemaSuffix]) != ""
}

// ConfigsToPrepare decodes only providers with a non-empty _SCHEMA.
func (c *Configuration) ConfigsToPrepare() ([]ProviderConfig, error) {
	var configs []ProviderConfig
	for _, variable := range c.Variables {
		name := variable.Name
		if !HasSchema(c.env, name) {
			continue
		}
		if !looksLikeJSONObject(c.env[name]) {
			return nil, fmt.Errorf("%s requires a JSON provider", name+schemaSuffix)
		}
		config, err := c.decode(name)
		if err != nil {
			return nil, err
		}
		configs = append(configs, config)
	}
	return configs, nil
}

func (c *Configuration) decode(name string) (ProviderConfig, error) {
	if config, ok := c.decoded[name]; ok {
		return config, nil
	}
	config, err := c.param.decode(c.env, name)
	if err != nil {
		return ProviderConfig{}, err
	}
	config.SchemaOptions = c.env[name+schemaSuffix]
	c.decoded[name] = config
	return config, nil
}
