package routing

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func routesFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "routes.json")
	replaceFile(t, path, content)
	return path
}

func replaceFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func modelOf(t *testing.T, store *Store) string {
	t.Helper()
	route, found := store.Find("coding")
	if !found {
		t.Fatal("route is missing")
	}
	return route.Models[0].Model
}

func TestReloadReplacesRoutesWhileTheyAreRead(t *testing.T) {
	path := routesFile(t, `{"coding": {"models": ["openai/old"], "on_failure": "fail"}}`)
	store, err := Open(path, providers)
	if err != nil {
		t.Fatal(err)
	}

	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			for range 1000 {
				if _, found := store.Find("coding"); !found {
					t.Error("route disappeared")
					return
				}
			}
		})
	}
	replaceFile(t, path, `{"coding": {"models": ["openai/new"], "on_failure": "fail"}}`)
	if err := store.Reload(); err != nil {
		t.Error(err)
	}
	readers.Wait()

	if got := modelOf(t, store); got != "new" {
		t.Errorf("got model %q, want new", got)
	}
}

func TestReloadKeepsOldRoutesWhenFileIsWrong(t *testing.T) {
	path := routesFile(t, `{"coding": {"models": ["openai/old"], "on_failure": "fail"}}`)
	store, err := Open(path, providers)
	if err != nil {
		t.Fatal(err)
	}
	replaceFile(t, path, `{broken`)
	if err := store.Reload(); err == nil {
		t.Error("got no error")
	}
	if got := modelOf(t, store); got != "old" {
		t.Errorf("got model %q, want old", got)
	}
}

func TestFindReturnsACopy(t *testing.T) {
	store, err := Open(routesFile(t, `{"coding": {"models": ["openai/big"], "on_failure": "fail"}}`), providers)
	if err != nil {
		t.Fatal(err)
	}
	route, _ := store.Find("coding")
	route.Models[0].Model = "changed"
	if got := modelOf(t, store); got != "big" {
		t.Errorf("table was changed from outside: %q", got)
	}
}

func TestModelsReturnsEachModelOnce(t *testing.T) {
	store, err := Open(routesFile(t, `{
		"a": {"models": ["openai/big", "openai/small"], "on_failure": "failover"},
		"b": {"models": ["openai/big"], "on_failure": "fail"}
	}`), providers)
	if err != nil {
		t.Fatal(err)
	}
	got := store.Models()
	slices.SortFunc(got, func(a, b Target) int { return strings.Compare(a.Model, b.Model) })
	if want := []Target{{"openai", "big"}, {"openai", "small"}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
