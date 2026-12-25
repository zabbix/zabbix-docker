// Package vault fetches credentials from HashiCorp Vault or CyberArk.
package vault

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/httpapi"
)

// Credentials contains a username and password fetched from Vault.
type Credentials struct {
	Username string
	Password string
}

// ResolveDBCredentials fetches database credentials when ZBX_VAULTDBPATH is
// configured. It returns nil without an error when Vault is not used for the
// database.
func ResolveDBCredentials(env bootstrap.Environment) (*Credentials, error) {
	path := env["ZBX_VAULTDBPATH"]
	if path == "" {
		return nil, nil
	}

	bootstrap.LogInfo("***** Connecting to vault... ******")

	ctx, stop := bootstrap.TerminationContext()
	defer stop()

	creds, err := Fetch(ctx, env, path)
	if err != nil {
		return nil, err
	}

	return &creds, nil
}

// Fetch retrieves credentials at path from the Vault selected by ZBX_VAULT.
func Fetch(ctx context.Context, env bootstrap.Environment, path string) (Credentials, error) {
	vaultURL := strings.TrimSuffix(env["ZBX_VAULTURL"], "/")
	path = strings.Trim(path, "/")

	if vaultURL == "" || path == "" {
		return Credentials{}, errors.New("ZBX_VAULTURL and a Vault secret path must be set")
	}

	switch env["ZBX_VAULT"] {
	case "HashiCorp":
		return fetchHashiCorp(ctx, env, vaultURL, path)
	case "CyberArk":
		return fetchCyberArk(ctx, env, vaultURL, path)
	default:
		return Credentials{}, errors.New("ZBX_VAULT has wrong value: HashiCorp or CyberArk are supported")
	}
}

func fetchHashiCorp(ctx context.Context, env bootstrap.Environment, baseURL, path string) (Credentials, error) {
	reqURL := hashicorpURL(baseURL, env["ZBX_VAULTPREFIX"], path)

	bootstrap.LogInfo("***** VAULT URL: %s", reqURL)

	tlsConfig, err := hashicorpTLSConfig(env)
	if err != nil {
		return Credentials{}, err
	}
	client := newVaultClient(tlsConfig)

	token, err := resolveHashiCorpToken(ctx, env, baseURL, client)
	if err != nil {
		return Credentials{}, err
	}

	data, err := requestWithRetry(ctx, client, http.MethodGet, reqURL, nil, http.Header{
		"X-Vault-Token": {token},
	})
	if err != nil {
		return Credentials{}, err
	}

	return decodeHashiCorp(data)
}

func resolveHashiCorpToken(ctx context.Context, env bootstrap.Environment, baseURL string, client *http.Client) (string, error) {
	if token := env["VAULT_TOKEN"]; token != "" {
		return token, nil
	}

	roleID := env["ZBX_VAULTAPPROLEID"]
	secretID := env["ZBX_VAULTAPPSECRETID"]
	if roleID == "" || secretID == "" {
		return "", errors.New("set VAULT_TOKEN or both ZBX_VAULTAPPROLEID and ZBX_VAULTAPPSECRETID for HashiCorp Vault")
	}

	return loginHashiCorpAppRole(ctx, client, baseURL, roleID, secretID)
}

func loginHashiCorpAppRole(ctx context.Context, client *http.Client, baseURL, roleID, secretID string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"role_id":   roleID,
		"secret_id": secretID,
	})

	data, err := requestWithRetry(ctx, client, http.MethodPost, baseURL+"/v1/auth/approle/login", payload, http.Header{
		"Content-Type": {"application/json"},
	})
	if err != nil {
		return "", fmt.Errorf("login to HashiCorp Vault with AppRole: %w", err)
	}

	var resp struct {
		Errors []string `json:"errors"`
		Auth   struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", fmt.Errorf("decode HashiCorp Vault AppRole response: %w", err)
	}
	if len(resp.Errors) != 0 {
		return "", fmt.Errorf("HashiCorp Vault AppRole login failed: %s", strings.Join(resp.Errors, ", "))
	}
	if resp.Auth.ClientToken == "" {
		return "", errors.New("HashiCorp Vault AppRole response does not contain a client token")
	}

	return resp.Auth.ClientToken, nil
}

func hashicorpTLSConfig(env bootstrap.Environment) (*tls.Config, error) {
	value := env["ZBX_VAULT_SSL_VERIFY"]
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "1", "true", "yes", "on":
		return vaultTLSConfig(env, false, nil)
	case "0", "false", "no", "off":
		return vaultTLSConfig(env, true, nil)
	default:
		return nil, fmt.Errorf("invalid ZBX_VAULT_SSL_VERIFY value %q", value)
	}
}

func vaultTLSConfig(env bootstrap.Environment, insecure bool, certificates []tls.Certificate) (*tls.Config, error) {
	config := &tls.Config{InsecureSkipVerify: insecure, Certificates: certificates}
	if insecure || env["ZBX_SSLCALOCATION"] == "" {
		return config, nil
	}
	roots, err := bootstrap.LoadCAPool(env["ZBX_SSLCALOCATION"])
	if err != nil {
		return nil, err
	}
	config.RootCAs = roots
	return config, nil
}

func hashicorpURL(baseURL, configuredPrefix, path string) string {
	prefix := strings.Trim(configuredPrefix, "/")
	if prefix == "" {
		// KV v2 API expects "data" right after the mount point (the first
		// path segment), the same way Zabbix server resolves its Vault paths.
		mount, secretPath, found := strings.Cut(path, "/")
		if !found {
			// No mount point in the path; keep the legacy shell entrypoint
			// behaviour of repeating the single segment.
			secretPath = path
		}
		prefix = "v1/" + mount + "/data"
		path = secretPath
	}

	return baseURL + "/" + prefix + "/" + path
}

func decodeHashiCorp(data []byte) (Credentials, error) {
	var resp struct {
		Errors []string `json:"errors"`
		Data   struct {
			Data struct {
				Username string  `json:"username"`
				Password *string `json:"password"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return Credentials{}, fmt.Errorf("decode HashiCorp Vault response: %w", err)
	}
	if len(resp.Errors) != 0 {
		return Credentials{}, fmt.Errorf("error getting secrets from vault: %s", strings.Join(resp.Errors, ", "))
	}

	return newCredentials("HashiCorp", resp.Data.Data.Username, resp.Data.Data.Password)
}

func fetchCyberArk(ctx context.Context, env bootstrap.Environment, baseURL, path string) (Credentials, error) {
	certFile := env["ZBX_VAULTTLSCERTFILE"]
	if certFile == "" {
		return Credentials{}, errors.New("if CyberArk is used, a Vault certificate file must be set")
	}

	keyFile := env.ValueOrDefaultNonEmpty("ZBX_VAULTTLSKEYFILE", certFile)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return Credentials{}, fmt.Errorf("load CyberArk client certificate: %w", err)
	}

	reqURL := cyberArkURL(baseURL, env["ZBX_VAULTPREFIX"], path)

	bootstrap.LogInfo("***** VAULT URL: %s", reqURL)

	tlsConfig, err := vaultTLSConfig(env, false, []tls.Certificate{cert})
	if err != nil {
		return Credentials{}, err
	}
	client := newVaultClient(tlsConfig)

	data, err := requestWithRetry(ctx, client, http.MethodGet, reqURL, nil, http.Header{
		"Content-Type": {"application/json"},
	})
	if err != nil {
		return Credentials{}, err
	}

	return decodeCyberArk(data)
}

func cyberArkURL(baseURL, prefix, path string) string {
	if prefix == "" {
		prefix = "/AIMWebService/api/Accounts?"
	} else if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}

	return baseURL + prefix + path
}

func decodeCyberArk(data []byte) (Credentials, error) {
	var resp struct {
		ErrorCode string  `json:"ErrorCode"`
		Username  string  `json:"UserName"`
		Password  *string `json:"Content"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return Credentials{}, fmt.Errorf("decode CyberArk response: %w", err)
	}
	if resp.ErrorCode != "" {
		return Credentials{}, fmt.Errorf("error getting secrets from vault: %s", resp.ErrorCode)
	}

	return newCredentials("CyberArk", resp.Username, resp.Password)
}

func newCredentials(provider, username string, password *string) (Credentials, error) {
	if username == "" {
		return Credentials{}, fmt.Errorf("vault response from %s does not contain a username", provider)
	}
	if password == nil {
		return Credentials{}, fmt.Errorf("vault response from %s does not contain a password", provider)
	}

	return Credentials{Username: username, Password: *password}, nil
}

const (
	maxAttempts = 3
	retryDelay  = 5 * time.Second
)

func newVaultClient(tlsConfig *tls.Config) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	return &http.Client{Timeout: 10 * time.Second, Transport: transport}
}

func requestWithRetry(ctx context.Context, client *http.Client, method, reqURL string, body []byte, headers http.Header) ([]byte, error) {
	var data []byte
	err := bootstrap.Retry(ctx, bootstrap.RetryOptions{
		Attempts: maxAttempts,
		Interval: retryDelay,
		OnRetry: func(error) {
			bootstrap.LogInfo("**** Vault is not available. Waiting %s... ****", retryDelay)
		},
	}, func() error {
		req, err := http.NewRequestWithContext(ctx, method, reqURL, bytes.NewReader(body))
		if err != nil {
			return bootstrap.Stop(err)
		}

		req.Header = headers.Clone()
		resp, err := client.Do(req)
		if err != nil {
			return err
		}

		responseBody, readErr := httpapi.ReadBody(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			statusErr := vaultStatusError(resp.Status, responseBody)
			if !retryableVaultStatus(resp.StatusCode) {
				return bootstrap.Stop(statusErr)
			}

			return statusErr
		}
		if errors.Is(readErr, httpapi.ErrResponseTooLarge) {
			return bootstrap.Stop(fmt.Errorf("vault %w", readErr))
		}
		if readErr != nil {
			return fmt.Errorf("read Vault response: %w", readErr)
		}
		data = responseBody

		return nil
	})
	if err != nil {
		return nil, err
	}

	return data, nil
}

func vaultStatusError(status string, body []byte) error {
	err := fmt.Errorf("vault request failed with status %s", status)
	var details struct {
		Errors    []string `json:"errors"`
		ErrorCode string   `json:"ErrorCode"`
	}
	if json.Unmarshal(body, &details) != nil {
		return err
	}
	if len(details.Errors) > 0 {
		return fmt.Errorf("%w: %s", err, strings.Join(details.Errors, ", "))
	}
	if details.ErrorCode != "" {
		return fmt.Errorf("%w: %s", err, details.ErrorCode)
	}
	return err
}

func retryableVaultStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}
