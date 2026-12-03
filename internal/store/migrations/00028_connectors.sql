-- +goose Up
-- One row per connector an admin added: where its MCP server is, how people
-- sign in to it, who may use it and which of its tools change things.
-- oauth_client_secret_sealed is sealed by the gateway's sessions key; the
-- clear value is never stored. scopes and allowed_groups are JSON arrays of
-- strings, tool_modes a JSON object (tool name: read, write or off), tools a
-- JSON array snapshot of the upstream tool list. rev changes on every write.
-- oauth_issuer is the authorization server the connector was pinned to when
-- its MCP server's metadata was first read ('' while none is pinned), and
-- oauth_server a JSON object of that server's endpoints and what it
-- supports; sign-ins, refreshes and revocations use only these, never a
-- later discovery. oauth_server_moved is set when the metadata later named
-- another issuer: no sign-in starts until an admin saves the connector
-- again. oauth_authorize_params are extra parameters the sign-in sends to
-- the authorize endpoint (a JSON object of strings), copied from the
-- catalogue entry when the connector is made.
CREATE TABLE connectors (
    id                         TEXT PRIMARY KEY,
    slug                       TEXT NOT NULL UNIQUE,
    name                       TEXT NOT NULL,
    catalog_id                 TEXT NOT NULL,
    url                        TEXT NOT NULL,
    enabled                    BOOLEAN NOT NULL,
    oauth_registration         TEXT NOT NULL,
    oauth_client_id            TEXT NOT NULL,
    oauth_client_secret_sealed BYTEA,
    oauth_authorize_url        TEXT NOT NULL,
    oauth_token_url            TEXT NOT NULL,
    oauth_revoke_url           TEXT NOT NULL,
    scopes                     TEXT NOT NULL,
    allowed_groups             TEXT NOT NULL,
    tool_modes                 TEXT NOT NULL,
    tools                      TEXT NOT NULL,
    rev                        TEXT NOT NULL,
    created_at                 BIGINT NOT NULL,
    updated_at                 BIGINT NOT NULL,
    oauth_issuer               TEXT NOT NULL DEFAULT '',
    oauth_server               TEXT NOT NULL DEFAULT '{}',
    oauth_server_moved         BOOLEAN NOT NULL DEFAULT FALSE,
    oauth_authorize_params     TEXT NOT NULL DEFAULT '{}'
);

-- The token vault: one row per person and connector (subject is the
-- person's name; every connection is one person's own). access_sealed and
-- refresh_sealed are sealed by the gateway's sessions key and bound to this
-- row. resource is the MCP URL the tokens were issued for; they are sent
-- nowhere else. expires_at is NULL when the vendor gave none.
-- refreshing_until is a short claim so two replicas do not refresh at once.
CREATE TABLE connector_connections (
    id               TEXT PRIMARY KEY,
    connector_id     TEXT NOT NULL REFERENCES connectors (id) ON DELETE CASCADE,
    subject          TEXT NOT NULL,
    connected_by     TEXT NOT NULL,
    resource         TEXT NOT NULL,
    access_sealed    BYTEA NOT NULL,
    refresh_sealed   BYTEA,
    scopes           TEXT NOT NULL,
    status           TEXT NOT NULL,
    expires_at       BIGINT,
    refreshing_until BIGINT NOT NULL,
    rev              TEXT NOT NULL,
    created_at       BIGINT NOT NULL,
    updated_at       BIGINT NOT NULL,
    UNIQUE (connector_id, subject)
);
CREATE INDEX connector_connections_subject ON connector_connections (subject);

-- An OAuth sign-in in progress. state_hash is the SHA-256 of the state value
-- only the browser holds. person started it and is the only one who may
-- finish it. verifier_sealed is the PKCE verifier. connector_binding is what
-- its tokens will belong to (the connector's address, OAuth endpoints,
-- pinned authorization server and client id: store.Connector.SignInBinding),
-- so a change that leaves tokens good does not spoil it. Deleted when used.
CREATE TABLE connector_oauth_states (
    state_hash        BYTEA PRIMARY KEY,
    connector_id      TEXT NOT NULL REFERENCES connectors (id) ON DELETE CASCADE,
    connector_binding TEXT NOT NULL,
    person            TEXT NOT NULL,
    verifier_sealed   BYTEA NOT NULL,
    redirect_uri      TEXT NOT NULL,
    issuer            TEXT NOT NULL,
    created_at        BIGINT NOT NULL,
    expires_at        BIGINT NOT NULL
);
CREATE INDEX connector_oauth_states_expires_at ON connector_oauth_states (expires_at);

-- +goose Down
DROP INDEX connector_oauth_states_expires_at;
DROP TABLE connector_oauth_states;
DROP INDEX connector_connections_subject;
DROP TABLE connector_connections;
DROP TABLE connectors;
