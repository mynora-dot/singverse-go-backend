SELECT DISTINCT batch_id FROM artist_artwork_item WHERE artist_id=? AND (status='REVIEW' OR (? AND status IN ('PENDING','PROCESSING')));
