-- migrate:up
ALTER TABLE artist
  ADD COLUMN merged_into_id VARCHAR(36) NULL,
  ADD INDEX idx_artist_merged_into (merged_into_id),
  ADD CONSTRAINT fk_artist_merged_into FOREIGN KEY (merged_into_id) REFERENCES artist(id);

-- migrate:down
ALTER TABLE artist
  DROP FOREIGN KEY fk_artist_merged_into,
  DROP INDEX idx_artist_merged_into,
  DROP COLUMN merged_into_id;
