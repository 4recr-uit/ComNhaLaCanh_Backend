package auth

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

type RecoveryJob struct{ ID, Email, LeaseID string }

func (s *PostgresStore) EnqueueRecovery(ctx context.Context, email string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('password-recovery-queue'))`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM password_recovery_jobs WHERE created_at < NOW()-interval '1 hour'`); err != nil {
		return err
	}
	var n int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM password_recovery_jobs`).Scan(&n); err != nil {
		return err
	}
	if n >= 1000 {
		return ErrUnavailable
	}
	id, err := newID()
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO password_recovery_jobs(id,email) VALUES($1,$2)`, id, email); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *PostgresStore) ClaimRecovery(ctx context.Context) (*RecoveryJob, error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM password_recovery_jobs WHERE created_at < NOW()-interval '1 hour'`); err != nil {
		return nil, err
	}
	lease, err := newID()
	if err != nil {
		return nil, err
	}
	var j RecoveryJob
	err = s.pool.QueryRow(ctx, `UPDATE password_recovery_jobs SET lease_id=$1,lease_until=NOW()+interval '1 minute',attempts=attempts+1 WHERE id=(SELECT id FROM password_recovery_jobs WHERE available_at<=NOW() AND (lease_until IS NULL OR lease_until<NOW()) AND created_at>NOW()-interval '1 hour' ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING id::text,email,lease_id::text`, lease).Scan(&j.ID, &j.Email, &j.LeaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}
func (s *PostgresStore) CompleteRecovery(ctx context.Context, j *RecoveryJob) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM password_recovery_jobs WHERE id=$1 AND lease_id=$2`, j.ID, j.LeaseID)
	return err
}
func (s *PostgresStore) RetryRecovery(ctx context.Context, j *RecoveryJob) error {
	_, err := s.pool.Exec(ctx, `UPDATE password_recovery_jobs SET available_at=NOW()+interval '1 minute',lease_id=NULL,lease_until=NULL WHERE id=$1 AND lease_id=$2`, j.ID, j.LeaseID)
	return err
}
