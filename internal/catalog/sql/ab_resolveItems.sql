UPDATE artist_artwork_item SET status=?,message=?,updated_at=? WHERE artist_id=? AND (status='REVIEW' OR (? AND status IN ('PENDING','PROCESSING')));
