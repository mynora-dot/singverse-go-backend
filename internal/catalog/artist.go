package catalog

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"

	"github.com/mynora-dot/singverse-go-backend/internal/artistname"
	"github.com/mynora-dot/singverse-go-backend/internal/platform/search"
	"github.com/mynora-dot/singverse-go-backend/internal/platform/store"
)

func (s *Service) artistRecord(ctx context.Context, tx store.DBTX, id string) (map[string]any, error) {
	r, e := one(ctx, tx, s.q["a_find"], id)
	if errors.Is(e, sql.ErrNoRows) {
		e = fail(404, "歌手不存在")
	}
	return r, e
}
func (s *Service) artist(ctx context.Context, tx store.DBTX, id string) (map[string]any, error) {
	r, e := s.artistRecord(ctx, tx, id)
	if e == nil && r["merged_into_id"] != nil {
		return nil, fail(409, "歌手已合并，请刷新后重试")
	}
	return r, e
}
func (s *Service) resolvedArtist(ctx context.Context, tx store.DBTX, id string) (map[string]any, error) {
	r, e := s.artistRecord(ctx, tx, id)
	if e == nil && r["merged_into_id"] != nil {
		return s.artist(ctx, tx, str(r["merged_into_id"]))
	}
	return r, e
}
func (s *Service) loadArtistProfile(ctx context.Context, tx store.DBTX, r map[string]any) (map[string]any, error) {
	sources, e := query(ctx, tx, s.q["a_mergedSources"], r["id"])
	if e != nil {
		return nil, e
	}
	return artistProfile(r, sources)
}
func mergedArtistSources(rows []map[string]any) map[string][]map[string]any {
	sources := map[string][]map[string]any{}
	for _, row := range rows {
		if target := str(row["merged_into_id"]); target != "" {
			sources[target] = append(sources[target], row)
		}
	}
	return sources
}
func artistProfile(r map[string]any, sources []map[string]any) (map[string]any, error) {
	aliases, e := decode[[]string](r["aliases_json"])
	if e != nil {
		return nil, e
	}
	for _, source := range sources {
		names, e := decode[[]string](source["aliases_json"])
		if e != nil {
			return nil, e
		}
		aliases = append(aliases, str(source["name"]))
		aliases = append(aliases, names...)
	}
	aliases = artistname.Aliases(str(r["name"]), aliases)
	v := map[string]any{"id": r["id"], "name": r["name"], "type": r["artist_type"], "biography": r["biography"], "active": num(r["active"]) == 1, "revision": num(r["revision"]), "createdAt": r["created_at"], "updatedAt": r["updated_at"], "managed": true, "aliases": aliases, "automatic": r["name_key"] != nil}
	states := []string{}
	for _, kind := range []string{"portrait", "background"} {
		if r[kind+"_version"] != nil {
			v[kind+"Version"] = r[kind+"_version"]
			v[kind+"Path"] = "/api/v1/artists/" + str(r["id"]) + "/images/" + kind
		}
		state := str(r[kind+"_fetch_state"])
		if state == "" {
			state = "PENDING"
		}
		v[kind+"FetchState"] = state
		states = append(states, state)
		for _, key := range []string{"origin", "source", "attribution"} {
			if r[kind+"_"+key] != nil {
				suffix := map[string]string{"origin": "Origin", "source": "Source", "attribution": "Attribution"}[key]
				v[kind+suffix] = r[kind+"_"+key]
			}
		}
	}
	overall := "READY"
	for _, state := range []string{"NO_MATCH", "BLOCKED", "FAILED", "NEEDS_REVIEW", "RETRY", "PENDING", "PROCESSING"} {
		if has(state, states...) {
			overall = state
		}
	}
	v["fetchState"] = overall
	return v, nil
}
func (s *Service) ensureArtists(ctx context.Context, tx store.DBTX) (map[string][]map[string]any, error) {
	if e := s.exec(ctx, tx, "a_lock"); e != nil {
		return nil, e
	}
	return s.artistGroups(ctx, tx)
}

// artistGroups reads and materializes the registry while the caller holds a_lock.
func (s *Service) artistGroups(ctx context.Context, tx store.DBTX) (map[string][]map[string]any, error) {
	songs, e := s.library.LibrarySongs(ctx, tx)
	if e != nil {
		return nil, e
	}
	rows, e := query(ctx, tx, s.q["a_list"])
	if e != nil {
		return nil, e
	}
	byNameKey := make(map[string]map[string]any, len(rows))
	byID := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		byNameKey[str(row["name_key"])] = row
		byID[str(row["id"])] = row
	}
	groups := map[string][]map[string]any{}
	for _, raw := range songs {
		p := partyProjection(raw)
		seen := map[string]bool{}
		for _, name := range stringsArray(p["artists"]) {
			name = artistname.Normalize(name)
			if name == "" {
				continue
			}
			nameKey := sha(name)
			row := byNameKey[nameKey]
			if row == nil {
				id, at := artistname.ID(name), now()
				if e = s.exec(ctx, tx, "a_insert", id, name, nameKey, nameKey, at, at); e != nil {
					return nil, e
				}
				for _, kind := range []string{"PORTRAIT", "BACKGROUND"} {
					if e = s.exec(ctx, tx, "a_ensureFetch", id, kind); e != nil {
						return nil, e
					}
				}
				row = map[string]any{"id": id}
				byNameKey[nameKey] = row
			}
			if target := str(row["merged_into_id"]); target != "" {
				row = byID[target]
			}
			id := str(row["id"])
			if seen[id] {
				continue
			}
			if len(groups[id]) == 0 {
				for _, kind := range []string{"PORTRAIT", "BACKGROUND"} {
					column := strings.ToLower(kind) + "_fetch_state"
					if str(row[column]) == "DORMANT" {
						if e = s.exec(ctx, tx, "a_retryImage", id, kind); e != nil {
							return nil, e
						}
					}
				}
			}
			groups[id] = append(groups[id], raw)
			seen[id] = true
		}
	}

	for key, items := range groups {
		sort.Slice(items, func(i, j int) bool {
			a, b := str(items[i]["scannedAt"]), str(items[j]["scannedAt"])
			if a == b {
				return str(items[i]["id"]) < str(items[j]["id"])
			}
			return a > b
		})
		groups[key] = items
	}
	return groups, nil
}
func (s *Service) artistGet(ctx context.Context, id string) (any, error) {
	var out map[string]any
	e := store.WithinTx(ctx, s.db, func(tx store.DBTX) error {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return e
		}
		var e error
		out, e = s.artistWithCount(ctx, tx, id)
		return e
	})
	return out, e
}
func (s *Service) artistWithCount(ctx context.Context, tx store.DBTX, id string) (map[string]any, error) {
	groups, e := s.artistGroups(ctx, tx)
	if e != nil {
		return nil, e
	}
	r, e := s.resolvedArtist(ctx, tx, id)
	if e != nil {
		return nil, e
	}
	v, e := s.loadArtistProfile(ctx, tx, r)
	if e == nil {
		v["count"] = len(groups[str(r["id"])])
	}
	return v, e
}

type ArtistFilter struct {
	Q             string `json:"q"`
	Type          string `json:"type"`
	CountLessThan *int   `json:"countLessThan"`
	Artwork       string `json:"artwork"`
}

func (f ArtistFilter) validate() error {
	if !textValid(f.Q, 200, true) || !has(f.Type, "", "MALE", "FEMALE", "GROUP", "UNKNOWN") || f.CountLessThan != nil && (*f.CountLessThan < 1 || *f.CountLessThan > 1000000) || !has(f.Artwork, "", "MISSING", "REVIEW") {
		return fail(400, "歌手筛选条件无效")
	}
	return nil
}
func (s *Service) filteredArtists(ctx context.Context, tx store.DBTX, f ArtistFilter) ([]map[string]any, error) {
	if e := f.validate(); e != nil {
		return nil, e
	}
	groups, e := s.ensureArtists(ctx, tx)
	if e != nil {
		return nil, e
	}
	rows, e := query(ctx, tx, s.q["a_list"])
	if e != nil {
		return nil, e
	}
	items := []map[string]any{}
	sources := mergedArtistSources(rows)
	needle := search.Normalize(f.Q)
	for _, r := range rows {
		id := str(r["id"])
		if len(groups[id]) == 0 {
			continue
		}
		kind := str(r["artist_type"])
		if kind == "PERSON" {
			kind = "UNKNOWN"
		}
		if f.Type != "" && kind != f.Type || f.CountLessThan != nil && len(groups[id]) >= *f.CountLessThan {
			continue
		}
		if f.Artwork == "MISSING" && r["portrait_version"] != nil || f.Artwork == "REVIEW" && str(r["portrait_fetch_state"]) != "NEEDS_REVIEW" {
			continue
		}
		v, e := artistProfile(r, sources[id])
		if e != nil {
			return nil, e
		}
		if !artistname.Matches(str(r["name"]), v["aliases"].([]string), needle) {
			continue
		}
		v["count"] = len(groups[id])
		items = append(items, v)
	}
	return items, nil
}
func (s *Service) artistList(ctx context.Context, f ArtistFilter, p, size int, order string) (any, error) {
	if !has(order, "NAME_ASC", "UPDATED_DESC") {
		return nil, fail(400, "请选择有效的歌手排序方式")
	}
	if e := pages(p, size); e != nil {
		return nil, e
	}
	var items []map[string]any
	e := store.WithinTx(ctx, s.db, func(tx store.DBTX) error {
		var e error
		items, e = s.filteredArtists(ctx, tx, f)
		return e
	})
	if e != nil {
		return nil, e
	}
	if order == "UPDATED_DESC" {
		// Stored timestamps are UTC RFC3339Nano. Dropping Z also orders whole
		// seconds correctly against fractional seconds within the same second.
		sort.Slice(items, func(i, j int) bool {
			a := strings.TrimSuffix(str(items[i]["updatedAt"]), "Z")
			b := strings.TrimSuffix(str(items[j]["updatedAt"]), "Z")
			if a == b {
				return str(items[i]["id"]) < str(items[j]["id"])
			}
			return a > b
		})
	}
	return page(items, p, size), nil
}
func (s *Service) artistSongs(ctx context.Context, id string, p, size int) (any, error) {
	if e := pages(p, size); e != nil {
		return nil, e
	}
	var out any
	e := store.WithinTx(ctx, s.db, func(tx store.DBTX) error {
		groups, e := s.ensureArtists(ctx, tx)
		if e != nil {
			return e
		}
		items, ok := groups[id]
		if !ok {
			r, e := s.resolvedArtist(ctx, tx, id)
			if e != nil {
				return e
			}
			items, ok = groups[str(r["id"])]
			if !ok {
				return fail(404, "歌手不存在")
			}
		}
		out = page(items, p, size)
		return nil
	})
	return out, e
}
func (s *Service) category(ctx context.Context, id, kind string, revision int64) (any, error) {
	if !has(kind, "MALE", "FEMALE", "GROUP", "UNKNOWN") {
		return nil, fail(400, "歌手分类无效")
	}
	return s.tx(ctx, func(tx store.DBTX) (any, error) {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return nil, e
		}
		if _, e := s.artist(ctx, tx, id); e != nil {
			return nil, e
		}
		if e := s.cas(ctx, tx, "a_category", kind, now(), id, revision); e != nil {
			return nil, e
		}
		r, e := s.artist(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		return s.loadArtistProfile(ctx, tx, r)
	})
}
func imageKind(v string) (string, error) {
	if !has(v, "portrait", "background") {
		return "", fail(400, "图片类型只能是portrait或background")
	}
	return strings.ToUpper(v), nil
}
func (s *Service) artistImage(ctx context.Context, id, kind, expected string, b []byte, remove bool) (any, error) {
	k, e := imageKind(kind)
	if e != nil {
		return nil, e
	}
	return s.tx(ctx, func(tx store.DBTX) (any, error) {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return nil, e
		}
		if _, e := s.artist(ctx, tx, id); e != nil {
			return nil, e
		}
		old, e := one(ctx, tx, s.q["a_image"], id, k)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
		prior := ""
		if old != nil {
			prior = str(old["version"])
		}
		version := ""
		if !remove {
			version = sha(string(b))
		}
		if (!remove && prior != version) || remove && old != nil {
			if prior != expected {
				return nil, fail(409, "图片已变化，请刷新歌手资料后重试")
			}
			if remove {
				e = s.exec(ctx, tx, "a_removeImage", id, k)
			} else if old == nil {
				e = s.exec(ctx, tx, "a_insertImage", id, k, version, b)
			} else {
				e = s.exec(ctx, tx, "a_updateImage", version, b, id, k)
			}
			if e != nil {
				return nil, e
			}
			if e = s.exec(ctx, tx, "a_touch", now(), id); e != nil {
				return nil, e
			}
		}
		if !remove {
			if e = s.exec(ctx, tx, "a_imageSource", "UPLOAD", nil, nil, nil, id, k); e != nil {
				return nil, e
			}
		}
		if e = s.exec(ctx, tx, "a_deletePolicy", id, k); e != nil {
			return nil, e
		}
		if e = s.exec(ctx, tx, "a_insertPolicy", id, k, true); e != nil {
			return nil, e
		}
		state := "READY"
		if remove {
			state = "BLOCKED"
		}
		if e = s.exec(ctx, tx, "a_manualImageState", state, id, k); e != nil {
			return nil, e
		}
		if e = s.closeArtworkReviews(ctx, tx, id, k, "SKIPPED", "已采用手动图片设置，候选不再等待确认"); e != nil {
			return nil, e
		}
		r, e := s.artist(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		return s.loadArtistProfile(ctx, tx, r)
	})
}
func (s *Service) retryArtwork(ctx context.Context, id string) error {
	_, e := s.tx(ctx, func(tx store.DBTX) (any, error) {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return nil, e
		}
		if _, e := s.artist(ctx, tx, id); e != nil {
			return nil, e
		}
		for _, kind := range []string{"PORTRAIT", "BACKGROUND"} {
			if e := s.closeArtworkReviews(ctx, tx, id, kind, "SKIPPED", "已重新请求自动补图，旧候选不再生效"); e != nil {
				return nil, e
			}
			if e := s.exec(ctx, tx, "a_deletePolicy", id, kind); e != nil {
				return nil, e
			}
			if e := s.exec(ctx, tx, "a_retryImage", id, kind); e != nil {
				return nil, e
			}
		}
		return nil, s.exec(ctx, tx, "a_retry", id)
	})
	return e
}
func (s *Service) artistOverride(ctx context.Context, song string, reset bool, revision int64) (any, error) {
	return s.tx(ctx, func(tx store.DBTX) (any, error) {
		if reset {
			if e := s.exec(ctx, tx, "a_lock"); e != nil {
				return nil, e
			}
		}
		raw, e := s.library.SongWith(ctx, tx, song)
		if e != nil {
			return nil, e
		}
		source, path := str(raw["sourceId"]), sha(str(raw["relativePath"]))
		r, e := one(ctx, tx, s.q["a_override"], source, path)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
		rev := num(r["revision"])
		if !reset {
			return map[string]any{"revision": rev, "overridden": r["artists_json"] != nil}, nil
		}
		if rev != revision {
			return nil, fail(409, "歌手订正已变化，请刷新")
		}
		if e = s.exec(ctx, tx, "a_deleteOverride", source, path); e != nil {
			return nil, e
		}
		if e = s.exec(ctx, tx, "a_insertOverride", source, path, nil, revision+1); e != nil {
			return nil, e
		}
		if s.pathChanged != nil {
			if e = s.pathChanged(ctx, tx, source, str(raw["relativePath"])); e != nil {
				return nil, e
			}
		}
		return map[string]bool{"success": true}, nil
	})
}
func (s *Service) artworkSettings(ctx context.Context) (any, error) {
	var key *string
	e := s.db.QueryRowContext(ctx, s.q["a_fanartKey"]).Scan(&key)
	return map[string]bool{"fanartConfigured": key != nil}, e
}
func (s *Service) saveArtworkSettings(ctx context.Context, key *string, clear bool) (any, error) {
	if key != nil && !textValid(*key, 256, true) || clear && key != nil && strings.TrimSpace(*key) != "" {
		return nil, fail(400, "Fanart.tv 密钥无效或同时设置和清除")
	}
	_, e := s.tx(ctx, func(tx store.DBTX) (any, error) {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return nil, e
		}
		if clear {
			return nil, s.exec(ctx, tx, "a_saveFanartKey", nil)
		}
		if key != nil && strings.TrimSpace(*key) != "" {
			value, e := s.cipher.Encrypt(strings.TrimSpace(*key), "singverse:fanart-personal:v1")
			if e != nil {
				return nil, e
			}
			if e = s.exec(ctx, tx, "a_saveFanartKey", value); e != nil {
				return nil, e
			}
			return nil, s.exec(ctx, tx, "a_requeueMissingBackgrounds")
		}
		return nil, nil
	})
	if e != nil {
		return nil, e
	}
	return s.artworkSettings(ctx)
}

// ArtistEdited persists a NAS artist override in the caller's transaction.
func (s *Service) ArtistEdited(ctx context.Context, tx store.DBTX, source, relativePath string, artists []string) error {
	if e := s.exec(ctx, tx, "a_lock"); e != nil {
		return e
	}
	path := sha(relativePath)
	old, e := one(ctx, tx, s.q["a_override"], source, path)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	revision := num(old["revision"])
	if e = s.exec(ctx, tx, "a_deleteOverride", source, path); e != nil {
		return e
	}
	if e = s.exec(ctx, tx, "a_insertOverride", source, path, encode(artists), revision+1); e != nil {
		return e
	}
	if s.pathChanged != nil {
		return s.pathChanged(ctx, tx, source, relativePath)
	}
	return nil
}
func (s *Service) SetPathChanged(fn func(context.Context, store.DBTX, string, string) error) {
	s.pathChanged = fn
}
