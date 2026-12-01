SELECT COALESCE(SUM(CASE WHEN media_type = 'AUDIO' THEN bytes + residue_bytes ELSE 0 END), 0) AS audio_bytes,
       COALESCE(SUM(CASE WHEN media_type = 'VIDEO' THEN bytes + residue_bytes ELSE 0 END), 0) AS video_bytes
FROM song_cache_entry
