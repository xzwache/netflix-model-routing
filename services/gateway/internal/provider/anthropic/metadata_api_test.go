package anthropic

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"gateway/internal/config"
)

func TestFetchModelMetadata(t *testing.T) {
	const yes, no = `{"supported":true}`, `{"supported":false}`
	tests := map[string]struct {
		status int
		body   string
		want   []string
		fails  bool
	}{
		"some efforts": {200, `{"capabilities":{"effort":{"supported":true,"low":` + yes + `,"medium":` + yes + `,"high":` + yes + `,"xhigh":null,"max":` + no + `}}}`,
			[]string{"low", "medium", "high"}, false},
		"no effort setting": {200, `{"capabilities":{"effort":{"supported":false,"low":` + no + `}}}`, []string{}, false},
		"not known":         {200, `{"capabilities":null}`, nil, false},
		"unknown model":     {404, `{}`, nil, true},
		"not JSON":          {200, `<html>`, nil, true},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/models/claude" || r.Header.Get("X-Api-Key") != "sk-ant-test" {
					t.Errorf("got %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			}))
			defer upstream.Close()
			cfg := timeouts()
			cfg.URL, cfg.Key = upstream.URL, config.NewSecret("sk-ant-test")

			metadata, err := NewMetadataAPI(config.Anthropic{Provider: cfg}).FetchModelMetadata(t.Context(), "claude")
			if (err != nil) != test.fails {
				t.Errorf("got error %v", err)
			}
			if !slices.Equal(metadata.SupportedEfforts, test.want) || (metadata.SupportedEfforts == nil) != (test.want == nil) {
				t.Errorf("got %#v, want %#v", metadata.SupportedEfforts, test.want)
			}
		})
	}
}
