package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestPrepareServiceWindows(t *testing.T) {
	configDir := t.TempDir()
	for name, content := range map[string]string{
		"zabbix_agentd_aliases.conf":       "# Alias=\n",
		"zabbix_agentd_item_keys.conf":     "# DenyKey=system.run[*]\n",
		"zabbix_agentd_perf_counters.conf": "# PerfCounter=\n# PerfCounterEn=\n",
	} {
		testutil.WriteFile(t, filepath.Join(configDir, name), content)
	}

	env := bootstrap.Environment{
		"ZABBIX_CONF_DIR": configDir, "ZABBIX_USER_HOME_DIR": t.TempDir(),
		"ZBX_ALIAS_0":         "custom.echo:system.localtime",
		"ZBX_PERFCOUNTER_0":   `interrupts,"\Processor(0)\Interrupts/sec",60`,
		"ZBX_PERFCOUNTEREN_0": `interrupts.en,"\Processor(0)\Interrupts/sec",60`,
		"MYSQL_PASSWORD":      "password",
	}
	if err := prepareService(env); err != nil {
		t.Fatal(err)
	}
	if env["ZBX_PASSIVESERVERS"] != "zabbix-server" || env["ZBX_ACTIVESERVERS"] != "zabbix-server" {
		t.Fatalf("unexpected server configuration: %#v", env)
	}
	if env["MYSQL_PASSWORD"] != "password" {
		t.Fatal("Windows entrypoint removed a non-ZABBIX variable")
	}
	if _, found := env["ZABBIX_CONF_DIR"]; found {
		t.Fatal("ZABBIX_CONF_DIR was not removed")
	}
	aliases := testutil.ReadFile(t, filepath.Join(configDir, "zabbix_agentd_aliases.conf"))
	if !strings.Contains(aliases, "Alias=${ZBX_ALIAS_0}") {
		t.Fatalf("alias config: %s", aliases)
	}
	performanceCounters := testutil.ReadFile(t, filepath.Join(configDir, "zabbix_agentd_perf_counters.conf"))
	if !strings.Contains(performanceCounters, "PerfCounter=${ZBX_PERFCOUNTER_0}") ||
		!strings.Contains(performanceCounters, "PerfCounterEn=${ZBX_PERFCOUNTEREN_0}") {
		t.Fatalf("performance counter config: %s", performanceCounters)
	}
}
