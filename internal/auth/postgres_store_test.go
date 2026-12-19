package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestPostgresAccountPersistenceAndConcurrentDuplicate(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	scripts, _ := migrations.Embedded()
	if err := migrations.Apply(ctx, pool, scripts); err != nil {
		t.Fatal(err)
	}
	hasher := NewPasswordHasher(1)
	hash, err := hasher.Hash(ctx, "bếp nhà của chúng ta")
	if err != nil {
		t.Fatal(err)
	}
	input := VerifiedEmailUser{DisplayName: " Nguyễn An ", Email: " An+Kitchen@Example.com ", PasswordHash: hash, VerifiedAt: time.Now()}
	store := NewPostgresStore(pool)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := store.CreateVerifiedEmailUser(ctx, input); results <- err }()
	}
	wg.Wait()
	close(results)
	success, duplicates := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrEmailExists) {
			duplicates++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || duplicates != 7 {
		t.Fatalf("success %d duplicates %d", success, duplicates)
	}
	// New store instance retrieves the same persistent credential, including normalized email.
	account, err := NewPostgresStore(pool).FindEmailAccount(ctx, "AN+KITCHEN@example.com")
	if err != nil || account.User.DisplayName != "Nguyễn An" || !account.User.EmailVerified {
		t.Fatalf("account lookup: %+v %v", account.User, err)
	}
	if ok, err := hasher.Verify(ctx, "bếp nhà của chúng ta", account.PasswordHash); err != nil || !ok {
		t.Fatal("credential was not persisted correctly")
	}
	if _, err := store.FindEmailAccount(ctx, "an@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatal("plus-tag was incorrectly stripped")
	}
	if user, err := store.UserByID(ctx, account.User.ID); err != nil || user.ID != account.User.ID {
		t.Fatal("user lookup failed")
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status='disabled' WHERE id=$1`, account.User.ID); err != nil {
		t.Fatal(err)
	}
	account, err = store.FindEmailAccount(ctx, input.Email)
	if err != nil || account.User.Status != "disabled" {
		t.Fatal("account status lost")
	}
}

func TestPostgresCredentialFailureRollsBackProfile(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	scripts, _ := migrations.Embedded()
	if err := migrations.Apply(ctx, pool, scripts); err != nil {
		t.Fatal(err)
	}
	hash, err := NewPasswordHasher(1).Hash(ctx, "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a database failure after inserting users, not a pre-validation failure.
	if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_test_credential() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'simulated credential failure'; END $$;
	CREATE TRIGGER reject_credential BEFORE INSERT ON email_credentials FOR EACH ROW EXECUTE FUNCTION reject_test_credential()`); err != nil {
		t.Fatal(err)
	}
	_, err = NewPostgresStore(pool).CreateVerifiedEmailUser(ctx, VerifiedEmailUser{DisplayName: "An", Email: "an@example.com", PasswordHash: hash, VerifiedAt: time.Now()})
	if err == nil {
		t.Fatal("expected credential write failure")
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil || count != 0 {
		t.Fatal("orphan user survived rollback")
	}
}
