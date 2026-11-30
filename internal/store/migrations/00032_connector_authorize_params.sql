-- +goose Up
-- Extra parameters a connector's sign-in sends to the vendor's authorize
-- endpoint, as a JSON object of strings, copied from its catalogue entry
-- when the connector is made. Google issues a refresh token only to a
-- sign-in with access_type=offline (and again on a later sign-in only with
-- prompt=consent), so the connectors made from its entries get both.
ALTER TABLE connectors ADD COLUMN oauth_authorize_params TEXT NOT NULL DEFAULT '{}';
UPDATE connectors SET oauth_authorize_params = '{"access_type":"offline","prompt":"consent"}'
WHERE catalog_id IN ('google-gmail', 'google-calendar', 'google-drive');

-- +goose Down
ALTER TABLE connectors DROP COLUMN oauth_authorize_params;
