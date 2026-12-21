package notebook

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

const userA = "00000000-0000-4000-8000-000000000001"
const userB = "00000000-0000-4000-8000-000000000002"

func setup(t *testing.T) (*PostgresStore, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	if err := migrations.Apply(context.Background(), pool, list); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{userA, userB} {
		email := fmt.Sprintf("notebook%d@example.test", i)
		if _, err := pool.Exec(context.Background(), `INSERT INTO users(id,email,email_normalized,display_name) VALUES($1,$2,$2,'Notebook')`, id, email); err != nil {
			t.Fatal(err)
		}
	}
	return NewPostgresStore(pool), pool
}

func mutation(n int, recipe string, saved bool, revision int64) Mutation {
	return Mutation{OperationID: fmt.Sprintf("10000000-0000-4000-8000-%012d", n), RecipeID: recipe, Saved: saved, BaseRevision: revision}
}

func assertSnapshot(t *testing.T, got Snapshot, revision int64, ids ...string) {
	t.Helper()
	if ids == nil {
		ids = []string{}
	}
	if got.Revision != revision || !reflect.DeepEqual(got.SavedIDs, ids) {
		t.Fatalf("snapshot: %+v; expected %d %v", got, revision, ids)
	}
}

func TestPostgresNotebookReplayConflictIsolationAndDeletion(t *testing.T) {
	s, pool := setup(t)
	ctx := context.Background()
	initial, err := s.Read(ctx, userA)
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, initial, 0)
	add := mutation(1, "thit-kho-trung", true, 0)
	got, err := s.Apply(ctx, userA, add)
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 1, "thit-kho-trung")
	stale := mutation(2, "canh-rau-ngot", true, 0)
	got, err = s.Apply(ctx, userA, stale)
	if !errors.Is(err, ErrConflict) {
		t.Fatal("stale write accepted", err)
	}
	assertSnapshot(t, got, 1, "thit-kho-trung")
	stale.BaseRevision = 1
	got, err = s.Apply(ctx, userA, stale) // conflict did not consume UUID
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 2, "canh-rau-ngot", "thit-kho-trung")
	got, err = s.Apply(ctx, userA, mutation(3, "thit-kho-trung", false, 2))
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 3, "canh-rau-ngot")
	got, err = NewPostgresStore(pool).Apply(ctx, userA, add) // lost response, even after a store restart
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 3, "canh-rau-ngot")
	bad := add
	bad.Saved = false
	if _, err = s.Apply(ctx, userA, bad); !errors.Is(err, ErrInvalid) {
		t.Fatal("UUID reused with different payload", err)
	}
	got, err = s.Apply(ctx, userB, add) // IDs belong to each user, not a global namespace
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 1, "thit-kho-trung")
	got, err = s.Apply(ctx, userA, mutation(4, "no-longer-in-catalog", true, 3))
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 4, "canh-rau-ngot", "no-longer-in-catalog")
	if _, err = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, userA); err != nil {
		t.Fatal(err)
	}
	var receipts int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM notebook_operations WHERE user_id=$1`, userA).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("user deletion did not remove receipts", err)
	}
	got, err = s.Read(ctx, userB)
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, got, 1, "thit-kho-trung")
}

func TestPostgresNotebookConcurrentDevicesAndIdenticalRetries(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for n := 1; n <= 2; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := s.Apply(ctx, userA, mutation(n, fmt.Sprintf("dish-%d", n), true, 0))
			results <- err
		}(n)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success %d conflict %d", success, conflict)
	}
	identical := mutation(3, "common", true, 1)
	retries := make(chan error, 8)
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.Apply(ctx, userA, identical)
			if err == nil && got.Revision != 2 {
				err = fmt.Errorf("duplicate advanced revision to %d", got.Revision)
			}
			retries <- err
		}()
	}
	wg.Wait()
	close(retries)
	for err := range retries {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPostgresNotebookLimitDoesNotBlockRemovalOrConsumeReceipt(t *testing.T) {
	s, pool := setup(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO notebook_sync_state(user_id) VALUES($1)`, userA); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO notebook_favorites SELECT $1, 'dish-'||n FROM generate_series(1,5000) n`, userA); err != nil {
		t.Fatal(err)
	}
	add := mutation(1, "extra", true, 0)
	if _, err := s.Apply(ctx, userA, add); !errors.Is(err, ErrLimit) {
		t.Fatal("missing limit", err)
	}
	if _, err := s.Apply(ctx, userA, mutation(2, "dish-1", false, 0)); err != nil {
		t.Fatal(err)
	}
	add.BaseRevision = 1
	if _, err := s.Apply(ctx, userA, add); err != nil {
		t.Fatal("rejected operation consumed receipt", err)
	}
}

func TestNotebookMutationValidation(t *testing.T) {
	valid := mutation(1, "dish-1", false, 0)
	if !valid.Valid() {
		t.Fatal("false and zero are valid")
	}
	for _, bad := range []Mutation{{OperationID: "bad", RecipeID: "dish"}, {OperationID: valid.OperationID, RecipeID: "../dish"}, {OperationID: valid.OperationID, RecipeID: "dish", BaseRevision: -1}} {
		if bad.Valid() {
			t.Fatal("invalid mutation accepted", bad)
		}
	}
}
