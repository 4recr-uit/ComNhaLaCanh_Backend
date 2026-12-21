// Package notebook stores account-scoped favorites and durable operation receipts.
package notebook

import (
	"context"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxFavorites = 5000

var (
	ErrInvalid  = errors.New("invalid favorite mutation")
	ErrConflict = errors.New("favorite revision conflict")
	ErrLimit    = errors.New("favorite limit reached")
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type Snapshot struct {
	Revision int64    `json:"revision"`
	SavedIDs []string `json:"savedIds"`
}

type Mutation struct {
	OperationID  string `json:"operationId"`
	RecipeID     string `json:"recipeId"`
	Saved        bool   `json:"saved"`
	BaseRevision int64  `json:"baseRevision"`
}

func (m Mutation) Valid() bool {
	return uuidPattern.MatchString(m.OperationID) && idPattern.MatchString(m.RecipeID) && m.BaseRevision >= 0
}

type Store interface {
	Read(context.Context, string) (Snapshot, error)
	Apply(context.Context, string, Mutation) (Snapshot, error)
}

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func read(ctx context.Context, q queryer, userID string) (Snapshot, error) {
	s := Snapshot{SavedIDs: []string{}}
	// One statement gives the revision and collection the same MVCC snapshot.
	err := q.QueryRow(ctx, `SELECT revision, COALESCE((SELECT array_agg(recipe_id ORDER BY recipe_id)
		FROM notebook_favorites WHERE user_id=$1), ARRAY[]::text[])
		FROM notebook_sync_state WHERE user_id=$1`, userID).Scan(&s.Revision, &s.SavedIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

func (s *PostgresStore) Read(ctx context.Context, userID string) (Snapshot, error) {
	return read(ctx, s.pool, userID)
}

func (s *PostgresStore) Apply(ctx context.Context, userID string, m Mutation) (Snapshot, error) {
	if !m.Valid() {
		return Snapshot{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `INSERT INTO notebook_sync_state(user_id) VALUES($1) ON CONFLICT DO NOTHING`, userID); err != nil {
		return Snapshot{}, err
	}
	var revision int64
	if err = tx.QueryRow(ctx, `SELECT revision FROM notebook_sync_state WHERE user_id=$1 FOR UPDATE`, userID).Scan(&revision); err != nil {
		return Snapshot{}, err
	}
	var previous Mutation
	err = tx.QueryRow(ctx, `SELECT recipe_id,saved,base_revision FROM notebook_operations
		WHERE user_id=$1 AND operation_id=$2`, userID, m.OperationID).Scan(&previous.RecipeID, &previous.Saved, &previous.BaseRevision)
	if err == nil {
		if previous.RecipeID != m.RecipeID || previous.Saved != m.Saved || previous.BaseRevision != m.BaseRevision {
			return Snapshot{}, ErrInvalid
		}
		// Return today's snapshot, not the snapshot from when this receipt was created.
		return read(ctx, tx, userID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, err
	}
	if revision != m.BaseRevision {
		current, e := read(ctx, tx, userID)
		if e != nil {
			return Snapshot{}, e
		}
		return current, ErrConflict
	}
	if m.Saved {
		var count int
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT count(*), COALESCE(bool_or(recipe_id=$2),false)
			FROM notebook_favorites WHERE user_id=$1`, userID, m.RecipeID).Scan(&count, &exists); err != nil {
			return Snapshot{}, err
		}
		if count >= MaxFavorites && !exists {
			return Snapshot{}, ErrLimit
		}
		_, err = tx.Exec(ctx, `INSERT INTO notebook_favorites(user_id,recipe_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, userID, m.RecipeID)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM notebook_favorites WHERE user_id=$1 AND recipe_id=$2`, userID, m.RecipeID)
	}
	if err != nil {
		return Snapshot{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE notebook_sync_state SET revision=revision+1 WHERE user_id=$1`, userID); err != nil {
		return Snapshot{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO notebook_operations(user_id,operation_id,recipe_id,saved,base_revision)
		VALUES($1,$2,$3,$4,$5)`, userID, m.OperationID, m.RecipeID, m.Saved, m.BaseRevision); err != nil {
		return Snapshot{}, err
	}
	current, err := read(ctx, tx, userID)
	if err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, err
	}
	return current, nil
}
