// Package storetest opens migrated databases for tests without running the migrations
// each time.
//
// Every migration is parsed and run by modernc's SQLite, whose transpiled C shares
// process-wide locks (its allocator), so concurrent opens queue behind each other and
// under -race each one costs a lot: the API's tests spent most of their time migrating
// a fresh database per test. Open migrates one template database per test binary and
// gives each test a copy of the file; store.Open then finds nothing to apply.
package storetest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

var (
	once     sync.Once
	template []byte
	errTmpl  error
)

// Open returns the store in dataDir (which must exist and hold no database yet),
// already migrated, and closes it when the test ends.
func Open(t testing.TB, dataDir string) *store.Store {
	t.Helper()
	once.Do(func() { template, errTmpl = build() })
	if errTmpl != nil {
		t.Fatal(errTmpl)
	}
	if err := os.WriteFile(filepath.Join(dataDir, store.FileName), template, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// build migrates a database in a temporary directory and returns a snapshot of it: one
// file, no WAL to go with it.
func build() (_ []byte, err error) {
	dir, err := os.MkdirTemp("", "nudge-storetest-")
	if err != nil {
		return nil, fmt.Errorf("template database: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("template database: %w", err)
	}
	defer func() { _ = st.Close() }()
	snap := filepath.Join(dir, "template.db")
	if err := st.Snapshot(ctx, snap); err != nil {
		return nil, fmt.Errorf("template database: %w", err)
	}
	b, err := os.ReadFile(snap) // #nosec G304 -- our own temporary file
	if err != nil {
		return nil, fmt.Errorf("template database: %w", err)
	}
	return b, nil
}
