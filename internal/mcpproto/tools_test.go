package mcpproto

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateTools(t *testing.T) {
	const policy = `"policy_ref":"p"`
	const instance = policy + `,"instance":"i"`
	const db = instance + `,"database":"d"`
	const table = db + `,"table":"orders"`
	const sql = db + `,"sql":"SELECT id FROM orders WHERE id=1"`
	const group = table + `,"where":[{"field":"id","operator":"in","value":[1,"2"]}],"group_by":[{"field":"city","normalize":"trim"}]`
	valid := map[string]string{
		"agent_readme":          `"session_id":"test_123","environment":"TEST","known_rules_digest":"` + strings.Repeat("a", 64) + `"`,
		"wait_for_pairing":      "",
		"get_connection_status": policy, "list_instances": policy, "list_databases": instance,
		"list_tables": db, "search_tables": db + `,"keyword":"下单"`,
		"get_table_ddl": table, "describe_table": table, "get_table_indexes": table,
		"explain_sql": sql, "validate_sql": sql, "query_sql": sql,
		"aggregate_query": group + `,"metrics":[{"function":"count","precision":0,"alias":"n"}],"having":[{"field":"n","operator":"gt","value":2}],"order_by":[{"field":"n","direction":"desc"}]`,
		"find_duplicates": group + `,"min_count":2,"include_details":true,"fields":["city"],"limit":100`,
		"join_query":      table + `,"where":[{"field":"base.id","operator":"eq","value":3}],"fields":["base.id"],"joins":[{"table":"items","alias":"i","on":[{"left":"base.id","right":"i.order_id"}]}]`,
	}
	for _, tool := range tools {
		body, ok := valid[tool.Name]
		if !ok {
			t.Fatal(tool.Name)
		}
		if err := Validate(tool.Name, json.RawMessage("{"+body+"}")); err != nil {
			t.Error(tool.Name, err)
		}
		delete(valid, tool.Name)
	}
	if len(valid) != 0 {
		t.Fatal(valid)
	}
}

func TestValidateRejectsUnexpectedArguments(t *testing.T) {
	const grouped = `{"policy_ref":"p","instance":"i","database":"d","table":"orders","where":[{"field":"id","operator":"eq","value":1}],"group_by":[{"field":"city"}],`
	cases := map[string][]string{
		"unknown":          {"{}"},
		"agent_readme":     {"null", "[]", "{}{}", `{"session_id":"short"}`, `{"session_id":"abcdefgh+"}`, `{"env":"TEST"}`, `{"environment":"TEST","environment":"PROD"}`, `{"environment":"prod"}`, `{"target_instance":"` + strings.Repeat("库", 257) + `"}`},
		"wait_for_pairing": {`{"policy_ref":"p"}`},
		"list_instances":   {`{"policy_ref":""}`, `{"policy_ref":null}`, `{"policy_ref":1}`},
		"find_duplicates":  {grouped + `"min_count":1}`, grouped + `"limit":1.5}`, grouped + `"limit":1000001}`, grouped + `"include_details":"true"}`, grouped + `"fields":[]}`},
		"aggregate_query":  {grouped + `"metrics":[{}]}`, grouped + `"metrics":[{"function":"count","extra":"x"}]}`, grouped + `"metrics":[{"function":"count","precision":9}]}`},
	}
	for name, inputs := range cases {
		for _, input := range inputs {
			if Validate(name, json.RawMessage(input)) == nil {
				t.Errorf("错误放行 %s %q", name, input)
			}
		}
	}
}
