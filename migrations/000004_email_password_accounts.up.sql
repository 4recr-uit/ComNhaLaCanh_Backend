BEGIN;

-- Email/password registration creates the account immediately without mailbox verification.
-- Existing Google users remain verified by migration 000003 and future Google sign-ins.
ALTER TABLE users ALTER COLUMN email_verified_at DROP NOT NULL;

COMMIT;
