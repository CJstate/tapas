-- +goose Up
-- A pending plan waits until it is approved, declined or withdrawn: plans no
-- longer expire. Decided plans are deleted a while after decided_at
-- (internal/plans), so that is what the janitor looks plans up by.
DROP INDEX plans_expires_at;
ALTER TABLE plans DROP COLUMN expires_at;
CREATE INDEX plans_decided_at ON plans (decided_at);

-- +goose Down
DROP INDEX plans_decided_at;
ALTER TABLE plans ADD COLUMN expires_at BIGINT NOT NULL DEFAULT 0;
UPDATE plans SET expires_at = created_at + 600000;
CREATE INDEX plans_expires_at ON plans (expires_at);
