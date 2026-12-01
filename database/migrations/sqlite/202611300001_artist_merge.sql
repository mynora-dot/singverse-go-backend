-- migrate:up
ALTER TABLE artist ADD COLUMN merged_into_id VARCHAR(36) REFERENCES artist(id);
CREATE INDEX idx_artist_merged_into ON artist(merged_into_id);

-- migrate:down
DROP INDEX idx_artist_merged_into;
ALTER TABLE artist DROP COLUMN merged_into_id;
