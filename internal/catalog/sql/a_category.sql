UPDATE artist SET artist_type=?,revision=revision+1,updated_at=? WHERE id=? AND revision=? AND merged_into_id IS NULL;
