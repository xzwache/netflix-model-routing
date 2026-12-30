package routing

import (
	"fmt"
	"os"
	"sync/atomic"
)

type Store struct {
	path      string
	providers map[string]struct{}
	table     atomic.Pointer[Table]
}

func Open(path string, providers map[string]struct{}) (*Store, error) {
	store := &Store{path: path, providers: providers}
	if err := store.Reload(); err != nil {
		return nil, err
	}
	return store, nil
}

func (store *Store) Reload() error {
	data, err := os.ReadFile(store.path)
	if err != nil {
		return fmt.Errorf("open routes failed %s: %w", store.path, err)
	}
	table, err := Parse(data, store.providers)
	if err != nil {
		return fmt.Errorf("parse routes failed %s: %w", store.path, err)
	}
	store.table.Store(table)
	return nil
}

func (store *Store) Find(alias string) (Route, bool) {
	if alias == "" {
		return Route{}, false
	}

	return store.table.Load().Find(alias)
}

// Models returns every model in the current routes once.
func (store *Store) Models() []Target {
	return store.table.Load().Models()
}
