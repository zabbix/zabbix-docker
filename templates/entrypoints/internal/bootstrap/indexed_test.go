package bootstrap

import (
	"testing"

	"github.com/zabbix/zabbix-docker/templates/entrypoints/internal/testutil"
)

func TestCollectIndexedUsesTheLongestPrefix(t *testing.T) {
	env := Environment{
		"ZBX_DENYKEY_0":        "system.run[*]",
		"ZBX_DENYKEY_REGEXP_1": "^system\\.run",
	}
	variables, err := CollectIndexed(env, []string{"ZBX_DENYKEY", "ZBX_DENYKEY_REGEXP"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(variables) != 2 || variables[1].Prefix != "ZBX_DENYKEY_REGEXP" {
		t.Fatalf("indexed variables = %#v", variables)
	}
}

func TestCollectIndexedValidation(t *testing.T) {
	tests := []struct {
		name string
		env  Environment
		want string
	}{
		{name: "unindexed", env: Environment{"ZBX_ALIAS": "value"}, want: "ZBX_ALIAS is not supported"},
		{name: "empty unindexed", env: Environment{"ZBX_ALIAS": ""}, want: "ZBX_ALIAS is not supported"},
		{name: "empty", env: Environment{"ZBX_ALIAS_0": ""}, want: "ZBX_ALIAS_0 must not be empty"},
		{name: "gap", env: Environment{"ZBX_ALIAS_1": "value"}, want: "index 0 is missing"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := CollectIndexed(test.env, []string{"ZBX_ALIAS"}, false)
			testutil.CheckError(t, err, test.want)
		})
	}
}

func TestCollectIndexedRejectsInvalidSuffix(t *testing.T) {
	for _, suffix := range []string{"BAD", "01", "O1", " 0", "1a", "-1"} {
		name := "ZBX_ALIAS_" + suffix
		_, err := CollectIndexed(Environment{name: "value"}, []string{"ZBX_ALIAS"}, true)
		testutil.CheckError(t, err, "invalid indexed variable "+name)
	}
}

func TestCollectIndexedIgnoresUnknownSuffix(t *testing.T) {
	variables, err := CollectIndexed(Environment{"ZBX_ALIAS_DESCRIPTION": "value"}, []string{"ZBX_ALIAS"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(variables) != 0 {
		t.Fatalf("indexed variables = %#v", variables)
	}
}
