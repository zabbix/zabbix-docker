// Package storageinit prepares databases for history and telemetry providers.
package storageinit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/storageprovider"
)

// PrepareHistory initializes the selected history providers without configuring Zabbix.
func PrepareHistory(env bootstrap.Environment) (int, error) {
	return prepareProviders(env, storageprovider.History, "history")
}

// PrepareTelemetry initializes the selected telemetry provider without configuring Zabbix.
func PrepareTelemetry(env bootstrap.Environment) (int, error) {
	return prepareProviders(env, storageprovider.Telemetry, "otel")
}

// ConfigureHistory prepares selected schemas and returns the history variables for the native configuration.
func ConfigureHistory(env bootstrap.Environment) ([]bootstrap.IndexedVariable, error) {
	return configureProviders(env, storageprovider.History, "history")
}

// ConfigureTelemetry prepares selected schemas and returns the telemetry variables for the native configuration.
func ConfigureTelemetry(env bootstrap.Environment) ([]bootstrap.IndexedVariable, error) {
	return configureProviders(env, storageprovider.Telemetry, "otel")
}

func prepareProviders(env bootstrap.Environment, param *storageprovider.Parameter, dataset string) (int, error) {
	configuration, err := storageprovider.NewConfiguration(env, param)
	if err != nil {
		return 0, err
	}
	configs, err := configuration.ConfigsToPrepare()
	if err != nil {
		return 0, err
	}
	return prepareSchemas(env, configs, dataset)
}

func configureProviders(env bootstrap.Environment, param *storageprovider.Parameter, dataset string) ([]bootstrap.IndexedVariable, error) {
	configuration, err := storageprovider.NewConfiguration(env, param)
	if err != nil {
		return nil, err
	}
	configs, err := configuration.ConfigsToPrepare()
	if err != nil {
		return nil, err
	}
	if err := configuration.ConfigureNative(); err != nil {
		return nil, err
	}
	if _, err := prepareSchemas(env, configs, dataset); err != nil {
		return nil, err
	}
	return configuration.Variables, nil
}

type preparation struct {
	name string
	run  func(context.Context) error
}

func (p preparation) prepare(ctx context.Context) error {
	const interval = 10 * time.Second
	return bootstrap.Retry(ctx, bootstrap.RetryOptions{
		Attempts: 3,
		Interval: interval,
		OnRetry: func(err error) {
			bootstrap.LogWarn("** %s: %v; retrying in %s", p.name, err, interval)
		},
	}, func() error {
		err := p.run(ctx)
		var connectionError *net.OpError
		if err != nil && (!errors.As(err, &connectionError) || connectionError.Op != "dial") {
			return bootstrap.Stop(err)
		}
		return err
	})
}

func prepareSchemas(env bootstrap.Environment, configs []storageprovider.ProviderConfig, dataset string) (int, error) {
	if len(configs) == 0 {
		return 0, nil
	}
	ctx, stop := bootstrap.TerminationContext()
	defer stop()

	var preparations []preparation
	for _, config := range configs {
		if dataset == "history" {
			if err := validateHistoryTypes(config.ValueTypes); err != nil {
				return 0, fmt.Errorf("%s: %w", config.Name, err)
			}
		}

		var task preparation
		var err error
		switch config.Provider {
		case "clickhouse":
			task, err = clickHousePreparation(ctx, env, dataset, config)
		case "elasticsearch":
			task, err = elasticsearchPreparation(config)
		default:
			err = fmt.Errorf("schema preparation is not supported for %s", config.Provider)
		}
		if err != nil {
			return 0, fmt.Errorf("%s: %w", config.Name, err)
		}
		task.name = config.Name
		preparations = append(preparations, task)
	}

	for _, task := range preparations {
		if err := task.prepare(ctx); err != nil {
			return 0, fmt.Errorf("%s: %w", task.name, err)
		}
	}
	return len(preparations), nil
}

func decodeOptions(raw string, options any) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(options); err != nil {
		return fmt.Errorf("invalid _SCHEMA: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("_SCHEMA must contain one JSON object")
	}
	return nil
}

func validateHistoryTypes(types []string) error {
	if len(types) == 0 {
		return errors.New("history schema requires value types")
	}
	for _, kind := range types {
		switch kind {
		case "dbl", "uint", "str", "text", "log", "json":
		default:
			return fmt.Errorf("unsupported history type %q", kind)
		}
	}
	return nil
}

func providerBool(fields map[string]any, key string, fallback bool) (bool, error) {
	value, exists := fields[key]
	if !exists {
		return fallback, nil
	}
	switch v := value.(type) {
	case bool:
		return v, nil
	case float64:
		if v == 0 || v == 1 {
			return v == 1, nil
		}
	}
	return false, fmt.Errorf("%s must be boolean or 0/1", key)
}
