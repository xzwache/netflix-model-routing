package models

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gateway/internal/routing"
)

var (
	opus   = routing.Target{Provider: "anthropic", Model: "opus"}
	haiku  = routing.Target{Provider: "anthropic", Model: "haiku"}
	openAI = routing.Target{Provider: "openai", Model: "gpt"}
)

func TestClosestSupportedEffort(t *testing.T) {
	tests := map[string]struct {
		efforts      []string
		wanted, want string
	}{
		"supported":      {[]string{"low", "high"}, "high", "high"},
		"one level down": {[]string{"low", "medium", "high", "max"}, "xhigh", "high"},
		"no setting":     {[]string{}, "high", ""},
		"only higher":    {[]string{"high"}, "low", ""},
		"unknown model":  {nil, "xhigh", "xhigh"},
		"unknown level":  {[]string{"low"}, "huge", "huge"},
		"not asked":      {[]string{"low"}, "", ""},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			if got := (Metadata{SupportedEfforts: test.efforts}).ClosestSupportedEffort(test.wanted); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

// fakeSource lets a test change what a source answers.
type fakeSource struct {
	fetched MetadataByTarget
	err     error
}

func (source *fakeSource) FetchMetadata(context.Context, []routing.Target) (MetadataByTarget, error) {
	return source.fetched, source.err
}

func checkMetadata(t *testing.T, cache *MetadataCache, target routing.Target, want Metadata) {
	t.Helper()
	if got := cache.Find(target); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", target, got, want)
	}
}

func TestLastSourceOverridesOnlyWhatItKnows(t *testing.T) {
	api := &fakeSource{fetched: MetadataByTarget{
		opus:  {SupportedEfforts: []string{"low"}, SystemMessagePlacement: SystemAnywhere},
		haiku: {SupportedEfforts: []string{"low"}},
	}}
	file := &fakeSource{fetched: MetadataByTarget{
		opus:  {SystemMessagePlacement: SystemOnlyAtStart},
		haiku: {SupportedEfforts: []string{}},
	}}
	cache := NewMetadataCache(api, file)
	checkMetadata(t, cache, opus, Metadata{})
	if err := cache.Refresh(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	checkMetadata(t, cache, opus, Metadata{SupportedEfforts: []string{"low"}, SystemMessagePlacement: SystemOnlyAtStart})
	checkMetadata(t, cache, haiku, Metadata{SupportedEfforts: []string{}})
	checkMetadata(t, cache, openAI, Metadata{})
}

func TestFailedSourceKeepsWhatItSaidEarlier(t *testing.T) {
	low, high := Metadata{SupportedEfforts: []string{"low"}}, Metadata{SupportedEfforts: []string{"high"}}
	source := &fakeSource{fetched: MetadataByTarget{opus: low, haiku: low}}
	cache := NewMetadataCache(source)
	if err := cache.Refresh(t.Context(), nil); err != nil {
		t.Fatal(err)
	}

	broken := errors.New("broken")
	source.fetched, source.err = MetadataByTarget{opus: high}, broken
	if err := cache.Refresh(t.Context(), nil); !errors.Is(err, broken) {
		t.Errorf("got error %v", err)
	}
	checkMetadata(t, cache, opus, high)
	checkMetadata(t, cache, haiku, low)

	source.err = nil
	if err := cache.Refresh(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	checkMetadata(t, cache, haiku, Metadata{})
}

type metadataAPIFunc func(model string) (Metadata, error)

func (f metadataAPIFunc) FetchModelMetadata(_ context.Context, model string) (Metadata, error) {
	return f(model)
}

func TestProviderAPISourceAsksOnlyAboutItsModels(t *testing.T) {
	api := NewProviderAPISource("anthropic", metadataAPIFunc(func(model string) (Metadata, error) {
		switch model {
		case "opus":
			return Metadata{SupportedEfforts: []string{"low"}}, nil
		case "haiku":
			return Metadata{}, errors.New("not found")
		}
		t.Errorf("asked about %q", model)
		return Metadata{}, nil
	}))
	fetched, err := api.FetchMetadata(t.Context(), []routing.Target{opus, haiku, openAI})
	if err == nil || !strings.Contains(err.Error(), "anthropic/haiku") {
		t.Errorf("got error %v, want one that names the model", err)
	}
	want := MetadataByTarget{opus: {SupportedEfforts: []string{"low"}}}
	if !reflect.DeepEqual(fetched, want) {
		t.Errorf("got %v, want %v", fetched, want)
	}
}

func TestOpenFileSource(t *testing.T) {
	tests := map[string]struct{ content, problem string }{
		"valid":           {`{"anthropic/opus": {"supported_efforts": ["low"], "system_message_placement": "only_at_start"}}`, ""},
		"no models":       {`{}`, ""},
		"not JSON":        {`{`, "models.json"},
		"typo in a field": {`{"anthropic/opus": {"effort": []}}`, "unknown field"},
		"no provider":     {`{"opus": {}}`, "provider/model"},
		"unknown effort":  {`{"anthropic/opus": {"supported_efforts": ["huge"]}}`, "huge"},
		"unknown place":   {`{"anthropic/opus": {"system_message_placement": "end"}}`, "system_message_placement"},
		"trailing data":   {`{} {}`, "after the JSON"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "models.json")
			if err := os.WriteFile(path, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := OpenFileSource(path)
			if test.problem == "" && err != nil {
				t.Errorf("got error %v", err)
			}
			if test.problem != "" && (err == nil || !strings.Contains(err.Error(), test.problem)) {
				t.Errorf("got error %v, want one with %q", err, test.problem)
			}
		})
	}
	if _, err := OpenFileSource(filepath.Join(t.TempDir(), "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got error %v for a missing file", err)
	}
}

func TestFileSourceReadsFileAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{}`)
	file, err := OpenFileSource(path)
	if err != nil {
		t.Fatal(err)
	}
	write(`{"anthropic/opus": {"system_message_placement": "only_at_start"}}`)
	fetched, err := file.FetchMetadata(t.Context(), nil)
	if err != nil || fetched[opus].SystemMessagePlacement != SystemOnlyAtStart {
		t.Errorf("got %v and error %v", fetched, err)
	}
}
