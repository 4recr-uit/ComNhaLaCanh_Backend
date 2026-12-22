package catalog

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func seedPostgresSyntheticRecipes(t *testing.T, pool interface {
	Exec(context.Context, string, ...any) (any, error)
}) {
	_ = pool
}

func TestPostgresSearchScaleBenchmarkAndExplain(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}

	seedStore := NewPostgresStore(pool)
	baseDS := buildSearchFixtureDataset()
	if err := seedStore.UpsertDataset(ctx, baseDS); err != nil {
		t.Fatalf("UpsertDataset: %v", err)
	}
	baseCount := len(baseDS.Recipes)

	// Run EXPLAIN (ANALYZE, BUFFERS) and benchmark across 1k, 5k, 10k recipes.
	prevTotal := baseCount
	for _, targetSize := range []int{1000, 5000, 10000} {
		toAdd := targetSize - prevTotal
		if toAdd > 0 {
			_, err := pool.Exec(ctx, `
				INSERT INTO recipes (id, title, search_text, category, default_servings, editorial_order, total_minutes)
				SELECT
					'r-' || g,
					(ARRAY['Thịt kho','Canh cá','Đậu hũ','Cá nướng','Bò kho','Bún gà','Cơm chiên','Súp nấm','Cá hấp','Tôm rang'])[1 + g % 10]
						|| ' ' || (ARRAY['gừng','sả','ớt','hành','tiêu','ngũ vị','mật ong'])[1 + g % 7]
						|| ' ' || g,
					'',
					(ARRAY['main','soup','vegetable'])[1 + g % 3],
					4,
					100 + g,
					10 + (g % 60)
				FROM generate_series($1::int, $2::int) g;
			`, prevTotal+1, targetSize)
			if err != nil {
				t.Fatalf("seed recipes %d..%d: %v", prevTotal+1, targetSize, err)
			}
			_, err = pool.Exec(ctx, `
				INSERT INTO recipe_ingredients (id, recipe_id, line_order, ingredient_id, display_name, role)
				SELECT
					'r-' || g || '-' || i,
					'r-' || g,
					i,
					ing.id,
					ing.name,
					CASE WHEN i <= 2 THEN 'main' ELSE 'optional' END
				FROM generate_series($1::int, $2::int) g
				CROSS JOIN generate_series(1, 8) i
				JOIN (SELECT row_number() OVER (ORDER BY id) AS k, id, name FROM ingredients) ing
					ON ing.k = 1 + ((g + i) % 24);
			`, prevTotal+1, targetSize)
			if err != nil {
				t.Fatalf("seed ingredients %d..%d: %v", prevTotal+1, targetSize, err)
			}
			prevTotal = targetSize
		}

		// Fresh PostgresStore instance to measure true cold snapshot load (separating SQL vs Go ranking).
		s := NewPostgresStore(pool)
		coldStart := time.Now()
		snap, err := s.snapshot(ctx)
		if err != nil {
			t.Fatalf("cold snapshot(n=%d): %v", targetSize, err)
		}
		sqlSnapDur := time.Since(coldStart)
		rankStart := time.Now()
		if _, err := s.ListRecipes(ctx, RecipeFilter{Query: "thit kho", PageSize: 20}); err != nil {
			t.Fatalf("cold ListRecipes(n=%d): %v", targetSize, err)
		}
		rankDur := time.Since(rankStart)
		t.Logf("PG n=%d cold_snapshot_sql_and_index=%s warm_first_rank=%s recipes=%d ings=%d", targetSize, sqlSnapDur, rankDur, len(snap.recipes), len(snap.ingredients))

		// Measure expired cache reload.
		s.cacheMu.Lock()
		s.cached.expires = time.Now().Add(-time.Second)
		s.cacheMu.Unlock()
		expStart := time.Now()
		if _, err := s.ListRecipes(ctx, RecipeFilter{Query: "thit kho", PageSize: 20}); err != nil {
			t.Fatalf("expired ListRecipes(n=%d): %v", targetSize, err)
		}
		t.Logf("PG n=%d expired_cache_reload_total=%s (snapshot_sql_count=3_selects_plus_begin_commit)", targetSize, time.Since(expStart))

		workloads := []struct {
			name   string
			filter RecipeFilter
		}{
			{"browse", RecipeFilter{Query: "", PageSize: 20}},
			{"title_thit_kho", RecipeFilter{Query: "thit kho", PageSize: 20}},
			{"title_ca_kho", RecipeFilter{Query: "ca kho", PageSize: 20}},
			{"auto_ing_nuoc_dua", RecipeFilter{Query: "nuoc dua", Scope: "auto", PageSize: 20}},
			{"explicit_ing_toi", RecipeFilter{Query: "tỏi", Scope: "ingredient", PageSize: 20}},
			{"no_result", RecipeFilter{Query: "khong ton tai xyz", PageSize: 20}},
			{"filtered_main_35m", RecipeFilter{Query: "thit kho", Category: "main", MaxMinutes: 35, PageSize: 20}},
		}

		const samples = 40
		for _, w := range workloads {
			times := make([]time.Duration, 0, samples)
			var total int
			var firstCursor string
			for i := 0; i < samples; i++ {
				start := time.Now()
				page, err := s.ListRecipes(ctx, w.filter)
				d := time.Since(start)
				if err != nil {
					t.Fatalf("n=%d workload=%s: %v", targetSize, w.name, err)
				}
				total = page.Total
				if i == 0 {
					firstCursor = page.NextCursor
				}
				times = append(times, d)
			}
			sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
			p50 := times[samples/2-1]
			p95 := times[int(float64(samples)*0.95)-1]
			t.Logf("PG n=%d %-20s page=1 total=%4d p50=%-10s p95=%-10s (samples=%d, sql_queries=0_warm)", targetSize, w.name, total, p50, p95, samples)

			if firstCursor != "" {
				p2Filter := w.filter
				p2Filter.Cursor = firstCursor
				p2Times := make([]time.Duration, 0, samples)
				for i := 0; i < samples; i++ {
					start := time.Now()
					if _, err := s.ListRecipes(ctx, p2Filter); err != nil {
						t.Fatalf("n=%d workload=%s page2: %v", targetSize, w.name, err)
					}
					p2Times = append(p2Times, time.Since(start))
				}
				sort.Slice(p2Times, func(i, j int) bool { return p2Times[i] < p2Times[j] })
				t.Logf("PG n=%d %-20s page=2 total=%4d p50=%-10s p95=%-10s (samples=%d, sql_queries=0_warm)", targetSize, w.name, total, p2Times[samples/2-1], p2Times[int(float64(samples)*0.95)-1], samples)
			}
		}

		// Measure 8 concurrent requests against a cold store.
		if targetSize == 10000 {
			concStore := NewPostgresStore(pool)
			var wg sync.WaitGroup
			startAll := time.Now()
			errs := make(chan error, 8)
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, err := concStore.ListRecipes(ctx, RecipeFilter{Query: "thit kho", PageSize: 20})
					errs <- err
				}()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatalf("concurrent cold search: %v", err)
				}
			}
			t.Logf("PG n=10000 concurrent_8_cold_total=%s", time.Since(startAll))

			// Measure context cancellation behavior when cacheMu is held by another goroutine.
			cancelStore := NewPostgresStore(pool)
			cancelStore.cacheMu.Lock()
			canceledCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
			cancelStart := time.Now()
			errCh := make(chan error, 1)
			go func() {
				_, err := cancelStore.ListRecipes(canceledCtx, RecipeFilter{Query: "thit kho", PageSize: 20})
				errCh <- err
			}()
			time.Sleep(40 * time.Millisecond)
			cancelStore.cacheMu.Unlock()
			cancelErr := <-errCh
			cancel()
			t.Logf("PG n=10000 cancel_while_waiting_cacheMu elapsed=%s err=%v", time.Since(cancelStart), cancelErr)

			// Verify snapshot invalidation after UpsertDataset and measure post-upsert reload.
			upsertStart := time.Now()
			if err := concStore.UpsertDataset(ctx, baseDS); err != nil {
				t.Fatalf("UpsertDataset invalidation check: %v", err)
			}
			upsertDur := time.Since(upsertStart)
			concStore.cacheMu.Lock()
			cleared := concStore.cached == nil
			concStore.cacheMu.Unlock()
			if !cleared {
				t.Fatalf("expected snapshot cache invalidated after UpsertDataset")
			}
			postUpsertStart := time.Now()
			if _, err := concStore.ListRecipes(ctx, RecipeFilter{Query: "thit kho", PageSize: 20}); err != nil {
				t.Fatalf("post-upsert ListRecipes: %v", err)
			}
			t.Logf("PG n=10000 upsert_dataset=%s post_upsert_reload=%s", upsertDur, time.Since(postUpsertStart))

			// EXPLAIN (ANALYZE, BUFFERS) on the real snapshot queries in internal/catalog/match_index.go.
			_, _ = pool.Exec(ctx, `ANALYZE recipes, recipe_ingredients, ingredients, ingredient_unit_conversions`)
			for _, tc := range []struct {
				name string
				sql  string
			}{
				{
					"snapshot_recipes",
					`EXPLAIN (ANALYZE, BUFFERS) SELECT id,title,search_text,coalesce(summary,''),category,coalesce(difficulty,''),spice_level,total_minutes,default_servings,editorial_order,image_url,coalesce(source,''),tags,tips FROM recipes ORDER BY editorial_order,id`,
				},
				{
					"snapshot_recipe_ingredients",
					`EXPLAIN (ANALYZE, BUFFERS) SELECT recipe_id,ingredient_id,display_name,quantity,coalesce(unit,''),coalesce(note,''),role FROM recipe_ingredients ORDER BY recipe_id,line_order`,
				},
				{
					"snapshot_ingredients_with_conversions",
					`EXPLAIN (ANALYZE, BUFFERS) SELECT i.id,i.name,i.aliases,i.state,i.avoid_tags,COALESCE(c.items,'[]'::jsonb) FROM ingredients i LEFT JOIN (SELECT ingredient_id,jsonb_agg(jsonb_build_object('unit',unit,'gramsPerUnit',grams_per_unit,'basisNote',basis_note)) items FROM ingredient_unit_conversions GROUP BY ingredient_id) c ON c.ingredient_id=i.id`,
				},
				{
					"editorial_order_index_limit20",
					fmt.Sprintf(`EXPLAIN (ANALYZE, BUFFERS) SELECT id, title FROM recipes ORDER BY editorial_order ASC, id ASC LIMIT 20`),
				},
				{
					"minutes_editorial_index_limit20",
					fmt.Sprintf(`EXPLAIN (ANALYZE, BUFFERS) SELECT id, title FROM recipes ORDER BY total_minutes ASC NULLS LAST, editorial_order ASC, id ASC LIMIT 20`),
				},
			} {
				rows, err := pool.Query(ctx, tc.sql)
				if err != nil {
					t.Fatalf("EXPLAIN %s: %v", tc.name, err)
				}
				t.Logf("--- %s ---", tc.name)
				for rows.Next() {
					var line string
					if err := rows.Scan(&line); err != nil {
						rows.Close()
						t.Fatal(err)
					}
					t.Log(line)
				}
				rows.Close()
			}
		}
	}
}
