package catalog

import (
	"context"
	"path/filepath"
	"testing"
)

func loadTestStore(t *testing.T) *MemoryStore {
	t.Helper()
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile(%s): %v", seedPath, err)
	}
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return store
}

func TestSeedDatasetSearchAndIdempotentUpsert(t *testing.T) {
	store := loadTestStore(t)
	ctx := context.Background()

	// Searching "dau phu" must return both raw dau-hu-trang and fried dau-hu-chien.
	ings, err := store.SearchIngredients(ctx, "dau phu", 20)
	if err != nil {
		t.Fatalf("SearchIngredients: %v", err)
	}
	foundRaw, foundFried := false, false
	for _, ing := range ings {
		if ing.ID == "dau-hu-trang" && ing.State == "raw" {
			foundRaw = true
		}
		if ing.ID == "dau-hu-chien" && ing.State == "fried" {
			foundFried = true
		}
	}
	if !foundRaw || !foundFried {
		t.Fatalf("expected both dau-hu-trang (raw) and dau-hu-chien (fried), got %+v", ings)
	}

	// Re-importing the exact same dataset must be idempotent (no duplicate recipes).
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("reload seed: %v", err)
	}
	beforeAll, _ := store.ListAllRecipes(ctx)
	if err := store.UpsertDataset(ctx, ds); err != nil {
		t.Fatalf("second UpsertDataset: %v", err)
	}
	afterAll, _ := store.ListAllRecipes(ctx)
	if len(afterAll) != len(beforeAll) {
		t.Fatalf("expected %d recipes after idempotent re-import, got %d", len(beforeAll), len(afterAll))
	}

	// Accent-insensitive multi-word recipe search.
	page, err := store.ListRecipes(ctx, RecipeFilter{Query: "toi rau muong"})
	if err != nil {
		t.Fatalf("ListRecipes: %v", err)
	}
	if len(page.Items) == 0 || page.Items[0].ID != "rau-muong" {
		t.Fatalf("expected rau-muong first for 'toi rau muong', got %+v", page.Items)
	}

	// Quickest sort & cursor pagination.
	p1, err := store.ListRecipes(ctx, RecipeFilter{Sort: "quickest", PageSize: 2})
	if err != nil {
		t.Fatalf("ListRecipes page 1: %v", err)
	}
	if len(p1.Items) != 2 || p1.NextCursor == "" {
		t.Fatalf("expected 2 items and nextCursor, got %d (%q)", len(p1.Items), p1.NextCursor)
	}
	if *p1.Items[0].TotalMinutes > *p1.Items[1].TotalMinutes {
		t.Fatalf("expected quickest sort ascending, got %d then %d", *p1.Items[0].TotalMinutes, *p1.Items[1].TotalMinutes)
	}
	p2, err := store.ListRecipes(ctx, RecipeFilter{Sort: "quickest", PageSize: 2, Cursor: p1.NextCursor})
	if err != nil {
		t.Fatalf("ListRecipes page 2: %v", err)
	}
	if len(p2.Items) == 0 || p2.Items[0].ID == p1.Items[0].ID || p2.Items[0].ID == p1.Items[1].ID {
		t.Fatalf("expected distinct items on page 2, got %+v", p2.Items)
	}

	// Changing filter with old cursor must return ErrInvalidCursor.
	if _, err := store.ListRecipes(ctx, RecipeFilter{Category: "soup", Cursor: p1.NextCursor}); err != ErrInvalidCursor {
		t.Fatalf("expected ErrInvalidCursor when mixing filter and old cursor, got %v", err)
	}

	// Core recipe dau-hu must split salt and sugar into separate lines.
	dauHu, err := store.GetRecipe(ctx, "dau-hu")
	if err != nil {
		t.Fatalf("GetRecipe(dau-hu): %v", err)
	}
	hasSalt, hasSugar := false, false
	for _, line := range dauHu.Ingredients {
		if line.IngredientID == "muoi" && line.Role == RoleToTaste {
			hasSalt = true
		}
		if line.IngredientID == "duong" && line.Role == RoleToTaste {
			hasSugar = true
		}
	}
	if !hasSalt || !hasSugar {
		t.Fatalf("expected dau-hu to separate muoi and duong to_taste lines")
	}
}
