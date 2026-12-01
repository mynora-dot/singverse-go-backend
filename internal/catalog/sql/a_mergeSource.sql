UPDATE artist SET merged_into_id=?,revision=revision+1,updated_at=? WHERE id=? AND revision=? AND merged_into_id IS NULL;
