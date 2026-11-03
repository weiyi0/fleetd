-- Applied on every start; keep every statement idempotent.

CREATE TABLE IF NOT EXISTS machines (
    id          bigserial PRIMARY KEY,
    pubkey      bytea       NOT NULL UNIQUE,
    name        text        NOT NULL,
    approved    boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    approved_at timestamptz,
    last_seen   timestamptz,
    remote_ip   text        NOT NULL DEFAULT '',
    info        jsonb,
    report      jsonb, -- latest proto.Report without Slow
    slow        jsonb  -- latest proto.Slow
);

CREATE TABLE IF NOT EXISTS metrics (
    machine_id bigint      NOT NULL REFERENCES machines ON DELETE CASCADE,
    ts         timestamptz NOT NULL,
    cpu        real NOT NULL,
    mem        real NOT NULL, -- percent used
    load1      real NOT NULL,
    rx         real NOT NULL, -- bytes/s on the default-route interface
    tx         real NOT NULL,
    PRIMARY KEY (machine_id, ts)
);

DROP TABLE IF EXISTS enroll_tokens; -- registration no longer needs a token

-- Agent keys an admin rejected; they are refused at the handshake.
CREATE TABLE IF NOT EXISTS blocked_keys (
    pubkey     bytea PRIMARY KEY,
    name       text        NOT NULL,
    remote_ip  text        NOT NULL DEFAULT '',
    blocked_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS admins (
    id             bigserial PRIMARY KEY,
    username       text   NOT NULL UNIQUE,
    password_hash  text   NOT NULL,
    totp_secret    bytea, -- NULL: two-factor disabled for this admin
    totp_last_step bigint NOT NULL DEFAULT 0
);
ALTER TABLE admins ALTER COLUMN totp_secret DROP NOT NULL;

CREATE TABLE IF NOT EXISTS sessions (
    token_hash bytea PRIMARY KEY,
    admin_id   bigint      NOT NULL REFERENCES admins ON DELETE CASCADE,
    csrf       text        NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS alerts (
    id          bigserial PRIMARY KEY,
    machine_id  bigint      NOT NULL REFERENCES machines ON DELETE CASCADE,
    kind        text        NOT NULL,
    message     text        NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS alerts_active ON alerts (machine_id, kind) WHERE resolved_at IS NULL;
CREATE INDEX IF NOT EXISTS alerts_started ON alerts (started_at DESC);

-- Signed agent release bundles (see proto/release.go). The server cannot sign; agents verify.
CREATE TABLE IF NOT EXISTS releases (
    id          bigserial PRIMARY KEY,
    version     text        NOT NULL,
    arch        text        NOT NULL,
    size        bigint      NOT NULL,
    bundle      bytea       NOT NULL,
    uploaded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (version, arch)
);

-- Audit log of signed commands and terminal sessions, one row per target machine.
-- Agents also log every command to their own journald.
CREATE TABLE IF NOT EXISTS commands (
    id          text        NOT NULL, -- Command.ID from the signed payload
    machine_id  bigint      NOT NULL REFERENCES machines ON DELETE CASCADE,
    kind        text        NOT NULL, -- exec | shell
    summary     text        NOT NULL,
    signer      text        NOT NULL, -- fingerprint of the signing key
    payload     bytea       NOT NULL,
    sig         bytea       NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    exit_code   int,
    error       text,
    output      bytea       NOT NULL DEFAULT '',
    truncated   boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (id, machine_id)
);
CREATE INDEX IF NOT EXISTS commands_started ON commands (started_at DESC);

-- Admin signing public keys registered from the admin page. Only used to pre-fill
-- trusted_signers in install.sh; every installed agent keeps its own list.
CREATE TABLE IF NOT EXISTS signers (
    pubkey     bytea PRIMARY KEY,
    name       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
