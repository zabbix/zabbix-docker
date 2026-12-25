package storageinit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestMixedHistorySchemas(t *testing.T) {
	chCalls, esCalls := 0, 0
	ch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { chCalls++; fmt.Fprintln(w, "1") }))
	defer ch.Close()
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		esCalls++
		if r.Method != "HEAD" || r.URL.Path != "/str" {
			t.Errorf("unexpected Elasticsearch request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer es.Close()
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0":          fmt.Sprintf(`{"provider":"clickhouse","url":%q,"db":"history","types":["uint"]}`, ch.URL),
		"ZBX_HISTORYPROVIDER_0_SCHEMA":   `{"create":false}`,
		"ZBX_HISTORYPROVIDER_1":          fmt.Sprintf(`{"provider":"elasticsearch","url":%q,"types":["str"]}`, es.URL),
		"ZBX_HISTORYPROVIDER_1_SCHEMA":   `{"create":false}`,
		"ZBX_TELEMETRYPROVIDER_0_SCHEMA": "invalid telemetry _SCHEMA",
	}
	if _, err := ConfigureHistory(env); err != nil {
		t.Fatal(err)
	}
	if chCalls == 0 || esCalls == 0 {
		t.Fatalf("history providers were not both checked: ClickHouse=%d Elasticsearch=%d", chCalls, esCalls)
	}
	for name, provider := range map[string]string{
		"ZBX_HISTORYPROVIDER_0": "clickhouse",
		"ZBX_HISTORYPROVIDER_1": "elasticsearch",
	} {
		if !strings.HasPrefix(env[name], provider+";") {
			t.Errorf("%s was not converted to native configuration: %q", name, env[name])
		}
		if _, ok := env[name+"_SCHEMA"]; ok {
			t.Errorf("%s_SCHEMA was not removed", name)
		}
	}
}

func TestElasticsearchOptions(t *testing.T) {
	const provider = `{"provider":"elasticsearch","url":"http://unused:9200","types":["str"]}`
	for _, test := range []struct{ raw, want string }{
		{`{}`, "_SCHEMA requires an explicit boolean create"},
		{`null`, "_SCHEMA requires an explicit boolean create"},
		{`{"create":true,"cluster":"x"}`, `unknown field "cluster"`},
		{`{"create":true,"shards":0}`, "shards must be positive"},
		{`{"create":true,"replicas":-1}`, "replicas non-negative"},
		{`{"create":false} {}`, "_SCHEMA must contain one JSON object"},
	} {
		t.Run(test.raw, func(t *testing.T) {
			env := bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": provider, "ZBX_HISTORYPROVIDER_0_SCHEMA": test.raw}
			_, err := PrepareHistory(env)
			testutil.CheckError(t, err, test.want)
		})
	}
	for _, value := range []string{`"daily"`, `2`} {
		env := bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": `{"provider":"elasticsearch","url":"http://unused:9200","types":["str"],"date_index":` + value + `}`, "ZBX_HISTORYPROVIDER_0_SCHEMA": `{"create":true}`}
		_, err := PrepareHistory(env)
		testutil.CheckError(t, err, "date_index must be boolean or 0/1")
	}
	env := bootstrap.Environment{"ZBX_HISTORYPROVIDER_0": provider}
	if count, err := PrepareHistory(env); err != nil || count != 0 {
		t.Fatalf("provider without _SCHEMA: count=%d error=%v", count, err)
	}
}
