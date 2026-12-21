package auth

import (
	"context"
	"testing"
)

func TestPostgresRecoveryQueueLeaseAndRetry(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	if err := s.EnqueueRecovery(ctx, "an@example.com"); err != nil {
		t.Fatal(err)
	}
	j, err := NewPostgresStore(pool).ClaimRecovery(ctx)
	if err != nil || j == nil || j.Email != "an@example.com" {
		t.Fatalf("claim: %+v %v", j, err)
	}
	if other, err := s.ClaimRecovery(ctx); err != nil || other != nil {
		t.Fatalf("duplicate claim: %+v %v", other, err)
	}
	if err = s.RetryRecovery(ctx, j); err != nil {
		t.Fatal(err)
	}
	if other, err := s.ClaimRecovery(ctx); err != nil || other != nil {
		t.Fatalf("premature retry: %+v %v", other, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE password_recovery_jobs SET available_at=NOW()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	next, err := s.ClaimRecovery(ctx)
	if err != nil || next == nil || next.LeaseID == j.LeaseID {
		t.Fatalf("retry claim: %+v %v", next, err)
	}
	if err = s.CompleteRecovery(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteRecovery(ctx, next); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM password_recovery_jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("count %d: %v", count, err)
	}
}
