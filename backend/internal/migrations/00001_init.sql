-- +goose Up
CREATE TABLE access_keys (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key_prefix TEXT NOT NULL,
    key_digest BYTEA NOT NULL UNIQUE CHECK (octet_length(key_digest) = 32),
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    CHECK ((status = 'revoked') = (revoked_at IS NOT NULL))
);

CREATE TABLE gateway_requests (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    request_id TEXT NOT NULL UNIQUE,
    endpoint TEXT NOT NULL CHECK (char_length(endpoint) <= 256),
    access_key_id BIGINT REFERENCES access_keys(id) ON DELETE RESTRICT,
    model TEXT,
    is_stream BOOLEAN,
    status TEXT NOT NULL CHECK (status IN ('in_progress','succeeded','failed','cancelled','rejected')),
    error_code TEXT,
    http_status SMALLINT,
    started_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    CHECK ((status = 'in_progress') = (finished_at IS NULL))
);

CREATE INDEX requests_by_key ON gateway_requests (access_key_id, started_at DESC);
CREATE INDEX unfinished_requests ON gateway_requests (started_at) WHERE status = 'in_progress';

CREATE TABLE upstream_attempts (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    gateway_request_id BIGINT NOT NULL REFERENCES gateway_requests(id) ON DELETE RESTRICT,
    attempt_no SMALLINT NOT NULL CHECK (attempt_no = 1),
    upstream_name TEXT NOT NULL,
    upstream_model TEXT NOT NULL,
    upstream_request_id TEXT CHECK (char_length(upstream_request_id) <= 256),
    status_code SMALLINT,
    outcome TEXT NOT NULL CHECK (outcome IN (
        'in_progress','completed','http_error','invalid_response','timeout',
        'connection_error','stream_interrupted','cancelled','internal_error','gateway_interrupted'
    )),
    started_at TIMESTAMPTZ NOT NULL,
    response_header_at TIMESTAMPTZ,
    first_event_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    usage_status TEXT NOT NULL CHECK (usage_status IN ('pending','upstream_reported','missing')),
    prompt_tokens BIGINT CHECK (prompt_tokens >= 0),
    completion_tokens BIGINT CHECK (completion_tokens >= 0),
    total_tokens BIGINT CHECK (total_tokens >= 0),
    usage_detail JSONB,
    usage_chunk_count INTEGER NOT NULL DEFAULT 0 CHECK (usage_chunk_count >= 0),
    UNIQUE (gateway_request_id, attempt_no),
    CHECK ((outcome = 'in_progress') = (finished_at IS NULL)),
    CHECK ((usage_status = 'pending') = (outcome = 'in_progress')),
    CHECK (usage_status <> 'missing' OR
        (prompt_tokens IS NULL AND completion_tokens IS NULL AND total_tokens IS NULL
         AND usage_detail IS NULL AND usage_chunk_count = 0))
);
