BEGIN;

-- Refuse to erase the verification state of accounts created by the new email flow.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE email_verified_at IS NULL) THEN
        RAISE EXCEPTION 'cannot restore email_verified_at NOT NULL while unverified email accounts exist';
    END IF;

    ALTER TABLE users ALTER COLUMN email_verified_at SET NOT NULL;
END
$$;

COMMIT;
