BEGIN;

CREATE TABLE notebook_sync_state (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 0 CHECK (revision >= 0)
);

-- No catalog FK: a temporarily unavailable recipe must not erase a bookmark.
CREATE TABLE notebook_favorites (
    user_id UUID NOT NULL REFERENCES notebook_sync_state(user_id) ON DELETE CASCADE,
    recipe_id TEXT NOT NULL CHECK (recipe_id ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$'),
    PRIMARY KEY (user_id, recipe_id)
);

-- Retain receipts for the lifetime of the account: retrying an old request can
-- never resurrect a favorite removed by a later request or another device.
CREATE TABLE notebook_operations (
    user_id UUID NOT NULL REFERENCES notebook_sync_state(user_id) ON DELETE CASCADE,
    operation_id UUID NOT NULL,
    recipe_id TEXT NOT NULL,
    saved BOOLEAN NOT NULL,
    base_revision BIGINT NOT NULL CHECK (base_revision >= 0),
    PRIMARY KEY (user_id, operation_id)
);

COMMIT;
