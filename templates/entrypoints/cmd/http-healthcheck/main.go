package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/httpapi"
)

const requestTimeout = 2 * time.Second

func main() {
	url, err := healthcheckURL(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	client := &http.Client{Timeout: requestTimeout}
	if err := checkHealth(client, url); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func healthcheckURL(args []string, getenv func(string) string) (string, error) {
	if len(args) == 1 && args[0] != "/ready" {
		return args[0], nil
	}
	if len(args) > 1 {
		return "", fmt.Errorf("usage: http-healthcheck [/ready|url]")
	}

	port := strings.TrimSpace(getenv("ZBX_LISTENHEALTHPORT"))
	if port == "" {
		port = "8081"
	}

	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", fmt.Errorf("invalid ZBX_LISTENHEALTHPORT %q: expected a port between 1 and 65535", port)
	}

	host := strings.TrimSpace(getenv("ZBX_LISTENIP"))
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}

	path := "/health"
	if len(args) == 1 {
		path = args[0]
	}
	target := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, strconv.Itoa(portNumber)),
		Path:   path,
	}
	return target.String(), nil
}

func checkHealth(client *http.Client, targetURL string) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("unexpected HTTP status: %s", response.Status)
	}
	if req.URL.Path != "/ready" {
		return nil
	}

	body, err := httpapi.ReadBody(response.Body)
	if err != nil {
		return err
	}
	var result struct {
		Ready bool `json:"ready"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("invalid readiness response: %w", err)
	}
	if !result.Ready {
		return fmt.Errorf("Bridge Adapter is not ready")
	}
	return nil
}
