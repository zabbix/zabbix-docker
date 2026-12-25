package web

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
)

func prepareNginx(env bootstrap.Environment) error {
	includes := env.ValueOrDefaultNonEmpty("NGINX_INCLUDES_DIR", "/etc/nginx/includes")
	configDir := env.ValueOrDefaultNonEmpty("ZABBIX_CONF_DIR", "/etc/zabbix")
	confDirectory := env.ValueOrDefaultNonEmpty("NGINX_CONFD_DIR", "/etc/nginx/http.d")
	ipv6 := ipv6Available()
	var listenHTTP, listenHealth, listenHTTPS string

	bootstrap.LogInfo("** Adding Zabbix virtual host (HTTP)")
	if err := bootstrap.ReplaceSymlink(filepath.Join(configDir, "nginx.conf"), filepath.Join(confDirectory, "nginx.conf")); err != nil {
		if !errors.Is(err, bootstrap.ErrMissingSymlinkSource) {
			return fmt.Errorf("enable Nginx HTTP virtual host: %w", err)
		}
		bootstrap.LogWarn("**** Impossible to enable HTTP virtual host")
	} else if ipv6 {
		listenHTTP = "listen [::]:8080;\nallow ::1;\n"
		listenHealth = "listen [::]:8081;\n"
	}

	sslDirectory := env.ValueOrDefaultNonEmpty("NGINX_SSL_CONFIG_DIR", "/etc/ssl/nginx")
	httpsSource := filepath.Join(configDir, "nginx_ssl.conf")
	httpsLink := filepath.Join(confDirectory, "nginx_ssl.conf")
	if bootstrap.RegularFile(filepath.Join(sslDirectory, "ssl.crt")) && bootstrap.RegularFile(filepath.Join(sslDirectory, "ssl.key")) && bootstrap.RegularFile(filepath.Join(sslDirectory, "dhparam.pem")) {
		bootstrap.LogInfo("** Enable SSL support for Nginx")
		if err := bootstrap.ReplaceSymlink(httpsSource, httpsLink); err != nil {
			if !errors.Is(err, bootstrap.ErrMissingSymlinkSource) {
				return fmt.Errorf("enable Nginx HTTPS virtual host: %w", err)
			}
			bootstrap.LogWarn("**** Impossible to enable HTTPS virtual host")
		} else if ipv6 {
			listenHTTPS = "listen [::]:8443 ssl;\nallow ::1;\n"
		}
	} else {
		if err := bootstrap.RemoveMatchingSymlink(httpsSource, httpsLink); err != nil {
			return fmt.Errorf("disable Nginx HTTPS virtual host: %w", err)
		}
		bootstrap.LogWarn("**** Impossible to enable SSL support for Nginx. Certificates are missing.")
	}

	maxExecutionTime, err := strconv.Atoi(env["ZBX_MAXEXECUTIONTIME"])
	if err != nil {
		return fmt.Errorf("invalid ZBX_MAXEXECUTIONTIME: %w", err)
	}

	serverCommon := filepath.Join(includes, "server-common.conf")
	if err := bootstrap.ReplaceInFile(serverCommon, map[string]string{
		"{FCGI_READ_TIMEOUT}": strconv.Itoa(maxExecutionTime + 1),
		"{HTTP_INDEX_FILE}":   env.ValueOrDefaultNonEmpty("HTTP_INDEX_FILE", "index.php"),
	}); err != nil {
		return err
	}

	if err := bootstrap.ReplaceInFile(env.ValueOrDefaultNonEmpty("NGINX_CONF_FILE", "/etc/nginx/nginx.conf"), map[string]string{
		"{EXPOSE_WEB_SERVER_INFO}": env["EXPOSE_WEB_SERVER_INFO"],
	}); err != nil {
		return err
	}

	accessLog := "access_log /var/log/nginx/access.log main;\n"
	if strings.EqualFold(env["ENABLE_WEB_ACCESS_LOG"], "false") {
		accessLog = "access_log off;\n"
	}

	var user, realIP string
	if os.Getuid() == 0 {
		user = fmt.Sprintf("user %s;\n", env["DAEMON_USER"])
	}
	if from := env["WEB_REAL_IP_FROM"]; from != "" {
		realIP = fmt.Sprintf("set_real_ip_from %s;\n", from)
		if header := env["WEB_REAL_IP_HEADER"]; header != "" {
			realIP += fmt.Sprintf("real_ip_header %s;\n", header)
		}
	}

	for name, content := range map[string]string{
		"user.conf":               user,
		"real-ip.conf":            realIP,
		"access-log.conf":         accessLog,
		"listen-ipv6.conf":        listenHTTP,
		"listen-ipv6-health.conf": listenHealth,
		"listen-ipv6-ssl.conf":    listenHTTPS,
	} {
		if err := os.WriteFile(filepath.Join(includes, name), []byte(content), 0o644); err != nil {
			return err
		}
	}

	return nil
}

func ipv6Available() bool {
	listener, err := net.Listen("tcp6", "[::]:0")
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}
