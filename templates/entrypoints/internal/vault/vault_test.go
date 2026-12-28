package vault

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestHashiCorpURL(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		path   string
		want   string
	}{
		{"mount and secret", "", "team/zabbix", "https://vault.example/v1/team/data/zabbix"},
		{"nested secret path", "", "secret/team/zabbix", "https://vault.example/v1/secret/data/team/zabbix"},
		{"no mount point", "", "zabbix", "https://vault.example/v1/zabbix/data/zabbix"},
		{"explicit prefix", "/custom/data/", "team/zabbix", "https://vault.example/custom/data/team/zabbix"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hashicorpURL("https://vault.example", tc.prefix, tc.path); got != tc.want {
				t.Fatalf("hashicorpURL(%q, %q) = %q, want %q", tc.prefix, tc.path, got, tc.want)
			}
		})
	}
}

func TestHashiCorpTLSConfig(t *testing.T) {
	for _, test := range []struct {
		name     string
		value    string
		insecure bool
		wantErr  bool
	}{
		{name: "default verifies"},
		{name: "true", value: "true"},
		{name: "one", value: "1"},
		{name: "yes", value: "yes"},
		{name: "on", value: "on"},
		{name: "false", value: "false", insecure: true},
		{name: "zero", value: "0", insecure: true},
		{name: "no", value: "no", insecure: true},
		{name: "off", value: "off", insecure: true},
		{name: "invalid", value: "sometimes", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, err := hashicorpTLSConfig(bootstrap.Environment{"ZBX_VAULT_SSL_VERIFY": test.value})
			if (err != nil) != test.wantErr {
				t.Fatalf("hashicorpTLSConfig() error = %v, wantErr = %t", err, test.wantErr)
			}
			if test.wantErr {
				return
			}
			if config.InsecureSkipVerify != test.insecure {
				t.Fatalf("InsecureSkipVerify = %t, want %t", config.InsecureSkipVerify, test.insecure)
			}
		})
	}
}

func TestHashiCorpUsesSSLCALocation(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "token" {
			t.Error("Vault token is missing")
		}
		_, _ = io.WriteString(w, `{"data":{"data":{"username":"zabbix","password":"secret"}}}`)
	}))
	defer server.Close()

	caDir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(caDir, "vault-ca.pem"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := Fetch(context.Background(), bootstrap.Environment{
		"ZBX_VAULT":            "HashiCorp",
		"ZBX_VAULTURL":         server.URL,
		"ZBX_VAULT_SSL_VERIFY": "true",
		"ZBX_SSLCALOCATION":    caDir,
		"VAULT_TOKEN":          "token",
	}, "secret/database")
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "zabbix" || creds.Password != "secret" {
		t.Fatalf("credentials=%#v", creds)
	}
}

func TestResolveDBCredentialsWithoutDBPath(t *testing.T) {
	creds, err := ResolveDBCredentials(bootstrap.Environment{
		"ZBX_VAULT":    "HashiCorp",
		"ZBX_VAULTURL": "https://vault.example.test",
		"VAULT_TOKEN":  "token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if creds != nil {
		t.Fatalf("credentials = %#v, want nil", creds)
	}
}

func TestDecodeHashiCorp(t *testing.T) {
	for _, test := range []struct {
		name      string
		response  string
		wantPass  string
		wantError string
	}{
		{
			name:     "credentials",
			response: `{"data":{"data":{"username":"zabbix","password":"secret"}}}`,
			wantPass: "secret",
		},
		{
			name:     "empty password",
			response: `{"data":{"data":{"username":"zabbix","password":""}}}`,
		},
		{
			name:      "missing username",
			response:  `{"data":{"data":{"password":"secret"}}}`,
			wantError: "username",
		},
		{
			name:      "empty username",
			response:  `{"data":{"data":{"username":"","password":"secret"}}}`,
			wantError: "username",
		},
		{
			name:      "missing password",
			response:  `{"data":{"data":{"username":"zabbix"}}}`,
			wantError: "password",
		},
		{
			name:      "error with credentials",
			response:  `{"errors":["access denied"],"data":{"data":{"username":"zabbix","password":"secret"}}}`,
			wantError: "access denied",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			creds, err := decodeHashiCorp([]byte(test.response))
			testutil.CheckError(t, err, test.wantError)
			if test.wantError != "" {
				return
			}
			if creds.Username != "zabbix" || creds.Password != test.wantPass {
				t.Fatalf("unexpected credentials: %#v", creds)
			}
		})
	}
}

func TestCyberArkWithoutClientCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"UserName":"zabbix","Content":"secret"}`)
	}))
	defer server.Close()

	caDir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	testutil.WriteFile(t, filepath.Join(caDir, "vault-ca.pem"), string(ca))

	creds, err := Fetch(t.Context(), bootstrap.Environment{
		"ZBX_VAULT":         "CyberArk",
		"ZBX_VAULTURL":      server.URL,
		"ZBX_SSLCALOCATION": caDir,
	}, "AppID=zabbix")
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "zabbix" || creds.Password != "secret" {
		t.Fatalf("unexpected credentials: %#v", creds)
	}
}

func TestCyberArkURL(t *testing.T) {
	for _, test := range []struct {
		name   string
		prefix string
		want   string
	}{
		{
			name: "default prefix",
			want: "https://vault.example/AIMWebService/api/Accounts?AppID=zabbix",
		},
		{
			name:   "configured prefix",
			prefix: "/AIMWebService/api/Accounts?",
			want:   "https://vault.example/AIMWebService/api/Accounts?AppID=zabbix",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := cyberArkURL("https://vault.example", test.prefix, "AppID=zabbix")
			if got != test.want {
				t.Fatalf("cyberArkURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDecodeCyberArk(t *testing.T) {
	for _, test := range []struct {
		name      string
		response  string
		wantPass  string
		wantError string
	}{
		{
			name:     "credentials",
			response: `{"UserName":"zabbix","Content":"secret"}`,
			wantPass: "secret",
		},
		{
			name:     "empty password",
			response: `{"UserName":"zabbix","Content":""}`,
		},
		{
			name:      "provider error",
			response:  `{"ErrorCode":"APPAP004E"}`,
			wantError: "APPAP004E",
		},
		{
			name:      "missing password",
			response:  `{"UserName":"zabbix"}`,
			wantError: "password",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			creds, err := decodeCyberArk([]byte(test.response))
			testutil.CheckError(t, err, test.wantError)
			if test.wantError != "" {
				return
			}
			if creds.Username != "zabbix" || creds.Password != test.wantPass {
				t.Fatalf("unexpected credentials: %#v", creds)
			}
		})
	}
}

func TestDBCredentialsResolvedSecrets(t *testing.T) {
	for _, mode := range []string{"token", "approle"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(vaultHandler(t, mode))
			defer server.Close()
			env := bootstrap.Environment{
				"ZBX_VAULT": "HashiCorp", "ZBX_VAULTURL": server.URL, "ZBX_VAULTDBPATH": "secret/database",
			}
			if mode == "approle" {
				env["ZBX_VAULTAPPROLEID"] = "role"
				env["ZBX_VAULTAPPSECRETID"] = "secret"
			} else {
				env["VAULT_TOKEN"] = "token"
			}
			creds, err := ResolveDBCredentials(env)
			if err != nil {
				t.Fatal(err)
			}
			if creds == nil || *creds != (Credentials{Username: "zabbix", Password: "password"}) {
				t.Fatalf("unexpected credentials: %v", creds)
			}
		})
	}
}

// vaultHandler serves database credentials and checks token or AppRole authentication.
func vaultHandler(t *testing.T, mode string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/approle/login":
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected AppRole method %s or content type %q", r.Method, r.Header.Get("Content-Type"))
			}
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if mode != "approle" || payload["role_id"] != "role" || payload["secret_id"] != "secret" {
				t.Errorf("unexpected AppRole login: %v", payload)
			}
			io.WriteString(w, `{"auth":{"client_token":"token"}}`)
		case "/v1/secret/data/database":
			if r.Header.Get("X-Vault-Token") != "token" {
				t.Error("Vault token was not supplied")
			}
			io.WriteString(w, `{"data":{"data":{"username":"zabbix","password":"password"}}}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}
}

func TestHashiCorpTokenAuthentication(t *testing.T) {
	token, err := resolveHashiCorpToken(context.Background(),
		bootstrap.Environment{
			"VAULT_TOKEN":          "token",
			"ZBX_VAULTAPPROLEID":   "unused-role",
			"ZBX_VAULTAPPSECRETID": "unused-secret",
		},
		"https://vault.example.test",
		&http.Client{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if token != "token" {
		t.Fatalf("token = %q", token)
	}
}

func TestHashiCorpAuthenticationValidation(t *testing.T) {
	for _, env := range []bootstrap.Environment{
		{},
		{"ZBX_VAULTAPPROLEID": "role"},
		{"ZBX_VAULTAPPSECRETID": "secret"},
	} {
		_, err := resolveHashiCorpToken(context.Background(), env, "https://vault.example.test", &http.Client{})
		testutil.CheckError(t, err, "ZBX_VAULTAPPROLEID and ZBX_VAULTAPPSECRETID")
	}
}

func TestHashiCorpAppRoleLoginRejectsInvalidResponse(t *testing.T) {
	for _, test := range []struct{ body, want string }{
		{`{"auth":{}}`, "client token"},
		{`{"errors":["login failed"],"auth":{"client_token":"token"}}`, "login failed"},
	} {
		client := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Body:       io.NopCloser(strings.NewReader(test.body)),
			}, nil
		})}
		_, err := loginHashiCorpAppRole(context.Background(), client, "https://vault.example.test", "role", "secret")
		testutil.CheckError(t, err, test.want)
	}
}

func TestRequestDoesNotRetryPermanentErrors(t *testing.T) {
	const status = "vault request failed with status 403 Forbidden"
	for _, test := range []struct {
		code       int
		body, want string
	}{
		{403, `{"errors":["invalid token","permission denied"],"auth":{"client_token":"secret"}}`, status + ": invalid token, permission denied"},
		{403, `{"ErrorCode":"APPAP004E","Content":"secret"}`, status + ": APPAP004E"},
		{403, `{"errors":[],"data":{"password":"secret"}}`, status},
		{403, "denied: sensitive response", status},
		{200, strings.Repeat("x", (1<<20)+1), "vault response exceeds 1 MiB"},
	} {
		attempts := 0
		client := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
			attempts++
			return &http.Response{
				StatusCode: test.code,
				Status:     fmt.Sprintf("%d %s", test.code, http.StatusText(test.code)),
				Body:       io.NopCloser(strings.NewReader(test.body)),
			}, nil
		})}

		_, err := requestWithRetry(context.Background(), client, http.MethodGet, "https://vault.example.test/secret", nil, nil)
		if attempts != 1 {
			t.Fatalf("HTTP %d: attempts = %d, want 1", test.code, attempts)
		}
		if err == nil || err.Error() != test.want {
			t.Fatalf("error = %v, want %q", err, test.want)
		}
	}
}

func TestRequestWithRetryRetriesTemporaryHTTPError(t *testing.T) {
	attempts := 0
	client := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		if attempts == 1 {
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Status:     "503 Service Unavailable",
				Body:       io.NopCloser(strings.NewReader("temporary failure")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(`{"data":"ok"}`)),
		}, nil
	})}

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		data, err := requestWithRetry(context.Background(), client, http.MethodGet, "https://vault.example.test/secret", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); attempts != 2 || elapsed != retryDelay {
			t.Fatalf("attempts = %d, elapsed = %s, want 2 and %s", attempts, elapsed, retryDelay)
		}
		if string(data) != `{"data":"ok"}` {
			t.Fatalf("response = %s", data)
		}
	})
}

func TestRequestWithRetryGivesUp(t *testing.T) {
	attempts := 0
	client := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		return nil, errors.New("connection refused")
	})}

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := requestWithRetry(context.Background(), client, http.MethodGet, "https://vault.example.test/secret", nil, nil)
		testutil.CheckError(t, err, "connection refused")
		if elapsed := time.Since(start); attempts != 3 || elapsed != 2*retryDelay {
			t.Fatalf("attempts = %d, elapsed = %s, want 3 and %s", attempts, elapsed, 2*retryDelay)
		}
	})
}

func TestNewVaultClientPreservesProxySupport(t *testing.T) {
	tlsConfig := &tls.Config{ServerName: "vault.example.test"}
	transport := newVaultClient(tlsConfig).Transport.(*http.Transport)
	if transport.Proxy == nil {
		t.Fatal("Vault transport does not use proxy environment variables")
	}
	if transport.TLSClientConfig != tlsConfig {
		t.Fatal("Vault TLS configuration was not applied")
	}
}
