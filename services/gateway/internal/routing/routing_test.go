package routing

import (
	"slices"
	"strings"
	"testing"
)

var providers = map[string]struct{}{"openai": {}, "anthropic": {}}

func TestParseKeepsOrderAndRule(t *testing.T) {
	table, err := Parse([]byte(`{
		"coding": {"models": ["openai/big", "anthropic/team/big"], "on_failure": "failover"},
		"contracts": {"models": ["openai/big"], "on_failure": "fail"}
	}`), providers)
	if err != nil {
		t.Fatal(err)
	}

	coding, found := table.Find("coding")
	want := []Target{{"openai", "big"}, {"anthropic", "team/big"}}
	if !found || !slices.Equal(coding.Models, want) || coding.OnFailure != Failover {
		t.Errorf("got %+v, found %t", coding, found)
	}
	if contracts, _ := table.Find("contracts"); contracts.OnFailure != Fail {
		t.Errorf("got %+v", contracts)
	}
	if _, found := table.Find("unknown"); found {
		t.Error("found a route that doesn't exist")
	}
}

func TestParseRefusesWrongRoutes(t *testing.T) {
	tests := map[string]struct{ json, problem string }{
		"not JSON":           {`{`, "read routes"},
		"empty":              {`{}`, "no routes"},
		"second JSON value":  {`{"a": {"models": ["openai/big"], "on_failure": "fail"}} {}`, "multiple JSON values"},
		"text after JSON":    {`{"a": {"models": ["openai/big"], "on_failure": "fail"}} x`, "trailing data"},
		"empty alias":        {`{"": {"models": ["openai/big"], "on_failure": "fail"}}`, "empty route alias"},
		"no models":          {`{"a": {"models": [], "on_failure": "fail"}}`, "no models"},
		"model only":         {`{"a": {"models": ["big"], "on_failure": "fail"}}`, "provider/model"},
		"unknown provider":   {`{"a": {"models": ["other/big"], "on_failure": "fail"}}`, "unknown provider"},
		"same model twice":   {`{"a": {"models": ["openai/big", "openai/big"], "on_failure": "failover"}}`, "duplicate"},
		"no rule":            {`{"a": {"models": ["openai/big"]}}`, "on_failure"},
		"nothing to fail to": {`{"a": {"models": ["openai/big"], "on_failure": "failover"}}`, "at least two"},
		"typo in a field":    {`{"a": {"models": ["openai/big"], "on_failur": "fail"}}`, "on_failur"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			_, err := Parse([]byte(test.json), providers)
			if err == nil || !strings.Contains(err.Error(), test.problem) {
				t.Errorf("got error %v, want one with %q", err, test.problem)
			}
		})
	}
}

func TestParseReportsEveryWrongRoute(t *testing.T) {
	_, err := Parse([]byte(`{"first": {"models": []}, "second": {"models": []}}`), providers)
	if err == nil || !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "second") {
		t.Errorf("got %v", err)
	}
}
