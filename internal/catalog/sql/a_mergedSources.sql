SELECT name,aliases_json FROM artist WHERE merged_into_id=? ORDER BY name,id;
