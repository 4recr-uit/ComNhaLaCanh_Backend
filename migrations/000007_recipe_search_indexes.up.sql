BEGIN;

CREATE INDEX IF NOT EXISTS idx_recipes_editorial_id
    ON recipes (editorial_order ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_recipes_minutes_editorial_id
    ON recipes (total_minutes ASC NULLS LAST, editorial_order ASC, id ASC);

COMMIT;
