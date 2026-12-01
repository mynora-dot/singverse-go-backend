SELECT COUNT(*) FROM metadata_document d
WHERE d.entity_type = 'SONG' AND d.suppressed = 0
  AND EXISTS (SELECT 1 FROM metadata_difference m WHERE m.entity_id = d.id)
