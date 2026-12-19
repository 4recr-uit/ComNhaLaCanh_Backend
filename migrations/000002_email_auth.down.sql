BEGIN;
DROP TABLE auth_rate_limits;
DROP TABLE auth_tokens;
DROP TABLE auth_sessions;
DROP TABLE registration_attempts;
DROP TABLE email_credentials;
DROP TABLE users;
COMMIT;
