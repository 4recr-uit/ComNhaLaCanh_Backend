BEGIN;

CREATE TABLE users (
    id UUID PRIMARY KEY,
    email TEXT NOT NULL CHECK (octet_length(email) BETWEEN 3 AND 254),
    email_normalized TEXT NOT NULL UNIQUE CHECK (email_normalized = lower(btrim(email))),
    display_name TEXT NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
    email_verified_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE email_credentials (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    password_hash TEXT NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    password_updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE registration_attempts (
    id UUID PRIMARY KEY,
    email TEXT NOT NULL,
    email_normalized TEXT NOT NULL,
    display_name TEXT NOT NULL,
    pending_password_hash TEXT,
    code_hmac BYTEA NOT NULL CHECK (octet_length(code_hmac) = 32),
    code_version INT NOT NULL DEFAULT 1 CHECK (code_version > 0),
    code_expires_at TIMESTAMPTZ NOT NULL,
    attempt_expires_at TIMESTAMPTZ NOT NULL,
    failed_attempts INT NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
    resend_count INT NOT NULL DEFAULT 0 CHECK (resend_count >= 0),
    resend_after TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    user_id UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (code_expires_at <= attempt_expires_at),
    CHECK (completed_at IS NULL OR user_id IS NOT NULL)
);
CREATE INDEX idx_registration_email ON registration_attempts(email_normalized);
CREATE INDEX idx_registration_expiry ON registration_attempts(attempt_expires_at);

CREATE TABLE auth_sessions (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    CHECK (expires_at > created_at)
);
CREATE INDEX idx_auth_sessions_user ON auth_sessions(user_id);
CREATE INDEX idx_auth_sessions_expiry ON auth_sessions(expires_at);

CREATE TABLE auth_tokens (
    id UUID PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES auth_sessions(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    kind TEXT NOT NULL CHECK (kind IN ('access', 'refresh')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    replaced_by UUID REFERENCES auth_tokens(id),
    CHECK (expires_at > created_at),
    CHECK (kind = 'refresh' OR (consumed_at IS NULL AND replaced_by IS NULL))
);
CREATE INDEX idx_auth_tokens_session ON auth_tokens(session_id);
CREATE INDEX idx_auth_tokens_expiry ON auth_tokens(expires_at);

CREATE TABLE auth_rate_limits (
    bucket_key BYTEA NOT NULL CHECK (octet_length(bucket_key) = 32),
    purpose TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    attempts INT NOT NULL CHECK (attempts >= 0),
    PRIMARY KEY (bucket_key, purpose, window_start),
    CHECK (expires_at > window_start)
);
CREATE INDEX idx_auth_rate_limits_expiry ON auth_rate_limits(expires_at);

COMMIT;
