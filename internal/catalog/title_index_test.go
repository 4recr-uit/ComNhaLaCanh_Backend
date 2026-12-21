package catalog_test

import (
	"sync"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestMemoryTitleSnapshots(t *testing.T) {
	store, err := catalog.NewMemoryStore(mustLoad(t))
	if err != nil {
		t.Fatal(err)
	}
	checkSnapshots(t, store)
}

func TestPostgresTitleSnapshots(t *testing.T) {
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err = migrations.Apply(t.Context(), pool, list); err != nil {
		t.Fatal(err)
	}
	store := catalog.NewPostgresStore(pool)
	if err = store.UpsertDataset(t.Context(), mustLoad(t)); err != nil {
		t.Fatal(err)
	}
	checkSnapshots(t, store)
}

func mustLoad(t *testing.T) catalog.Dataset {
	t.Helper()
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func checkSnapshots(t *testing.T, store catalog.Store) {
	t.Helper()
	ctx := t.Context()
	before, _, err := catalog.ChatData(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.ByTitle("rau muong xao toi")) != 1 {
		t.Fatal("missing initial title")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			index, _, err := catalog.ChatData(ctx, store)
			if err != nil || index != before {
				t.Error("snapshot not reused")
			}
		})
	}
	wg.Wait()
	ds := mustLoad(t)
	for j := range ds.Recipes {
		if ds.Recipes[j].ID == "rau-muong" {
			ds.Recipes[j].Title = "Rau muống luộc"
		}
	}
	if err = store.UpsertDataset(ctx, ds); err != nil {
		t.Fatal(err)
	}
	after, _, err := catalog.ChatData(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.ByTitle("rau muong luoc")) != 1 || len(after.ByTitle("rau muong xao toi")) != 0 || len(before.ByTitle("rau muong xao toi")) != 1 {
		t.Fatal("stale or mutated title snapshot")
	}
}
