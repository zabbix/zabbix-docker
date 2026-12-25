package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/bootstrap"
	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestMergeParameterValues(t *testing.T) {
	for _, test := range []struct{ name, input, value, want string }{
		{
			name:  "quoted values",
			input: "# DenyKey=system.run[*]\nOther=value\n",
			value: `"one,two"`,
			want:  "# DenyKey=system.run[*]\nDenyKey=one\nDenyKey=two\nOther=value\n",
		},
		{
			name:  "CRLF",
			input: "# DenyKey=system.run[*]\r\nOther=value\r\n",
			value: "one,two",
			want:  "# DenyKey=system.run[*]\nDenyKey=one\nDenyKey=two\nOther=value\n",
		},
		{
			name:  "existing values",
			input: "DenyKey=existing\n# DenyKey=system.run[*]\n",
			value: "existing,new",
			want:  "DenyKey=existing\nDenyKey=new\n# DenyKey=system.run[*]\n",
		},
		{
			name:  "empty value",
			input: "DenyKey=system.run[*]\nOther=value\n",
			want:  "Other=value\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.conf")
			if err := os.WriteFile(path, []byte(test.input), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := MergeParameterValues(path, "DenyKey", test.value); err != nil {
				t.Fatal(err)
			}
			data := testutil.ReadFile(t, path)
			if data != test.want {
				t.Fatalf("config:\n%q\nwant:\n%q", data, test.want)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			// Windows does not expose POSIX owner/group/other permission bits.
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
			}
		})
	}
}

func TestMergeParameterValuesDoesNotRewriteUnchangedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.conf")
	data := []byte("# DenyKey=system.run[*]\nOther=value\n")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}

	if err := MergeParameterValues(path, "DenyKey", ""); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(modified) {
		t.Fatalf("unchanged configuration was rewritten: modification time is %s", info.ModTime())
	}
}

func TestUpdateIndexedParameter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.conf")
	if err := os.WriteFile(path, []byte("# HistoryProvider=\nOther=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := bootstrap.Environment{
		"ZBX_HISTORYPROVIDER_0": "provider-one",
		"ZBX_HISTORYPROVIDER_1": "provider-two",
	}
	if err := UpdateIndexedParameter(env, path, "HistoryProvider", "ZBX_HISTORYPROVIDER"); err != nil {
		t.Fatal(err)
	}

	data := testutil.ReadFile(t, path)
	want := "# HistoryProvider=\n" +
		"HistoryProvider=${ZBX_HISTORYPROVIDER_0}\n" +
		"HistoryProvider=${ZBX_HISTORYPROVIDER_1}\n" +
		"Other=value\n"
	if data != want {
		t.Fatalf("config:\n%s\nwant:\n%s", data, want)
	}
	if env["ZBX_HISTORYPROVIDER_0"] == "" || env["ZBX_HISTORYPROVIDER_1"] == "" {
		t.Fatal("referenced indexed variables were removed")
	}
}

func TestUpdateIndexedParameterValidation(t *testing.T) {
	env := bootstrap.Environment{"ZBX_ALIAS": "custom:system.hostname"}
	err := UpdateIndexedParameter(env, "unused.conf", "Alias", "ZBX_ALIAS")
	testutil.CheckError(t, err, "ZBX_ALIAS is not supported")
}
