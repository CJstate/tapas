-- +goose Up
-- A sign-in in progress is bound to what its tokens belong to (the
-- connector's address, OAuth endpoints, pinned authorization server and
-- client id: store.Connector.SignInBinding), not to the connector's rev, so
-- a change that leaves tokens good (a new name, tool modes, a tools
-- snapshot) no longer spoils it. The sign-ins in progress were bound to a
-- rev and could never finish now: they go (a person starts again).
DELETE FROM connector_oauth_states;
ALTER TABLE connector_oauth_states RENAME COLUMN connector_rev TO connector_binding;

-- +goose Down
DELETE FROM connector_oauth_states;
ALTER TABLE connector_oauth_states RENAME COLUMN connector_binding TO connector_rev;
