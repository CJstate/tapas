-- +goose Up
CREATE TABLE person_offline_tokens (
    person       TEXT PRIMARY KEY,   -- the person's name, as sessions.person
    sealed       TEXT NOT NULL,
    rev          TEXT NOT NULL,      -- new on every write: compare-and-swap on rotation (Q14)
    gen          TEXT NOT NULL,      -- new on collection only: what the cache is keyed on (Q47)
    collected_at BIGINT NOT NULL,    -- Unix milliseconds
    updated_at   BIGINT NOT NULL,
    refreshing_until BIGINT NOT NULL DEFAULT 0  -- the refresh lease (Q89); set and compared by the database's clock (Q105)
);
-- Revocations that wait for Keycloak (Q87), stored apart from the live token so a new
-- collection never cancels one (Q95). Several rows per person.
-- Q101: a mark inserts exactly the row its DELETE ... RETURNING gave back.
CREATE TABLE person_offline_revocations (
    id           TEXT PRIMARY KEY,   -- newID per row (Q108; Q103 can add a second row with one gen)
    gen          TEXT NOT NULL,      -- the gen of the person_offline_tokens row it came from
    person       TEXT NOT NULL,
    sealed       TEXT NOT NULL,      -- that row's sealed value, unchanged
    requested_at BIGINT NOT NULL     -- Unix milliseconds
);
-- An admin's block (Q46) has its own table (Q58): the token row leaves the live table on
-- revoke and sealed is never empty. No removal and no clean-up deletes from it (Q60).
CREATE TABLE person_agent_blocks (
    person     TEXT PRIMARY KEY,
    blocked_by TEXT NOT NULL,        -- the admin's name
    blocked_at BIGINT NOT NULL
);
-- +goose Down
DROP TABLE person_agent_blocks;
DROP TABLE person_offline_revocations;
DROP TABLE person_offline_tokens;
