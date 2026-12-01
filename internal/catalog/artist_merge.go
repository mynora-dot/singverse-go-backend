package catalog

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/mynora-dot/singverse-go-backend/internal/platform/store"
)

type ArtistMerge struct {
	Target  ArtistSelection   `json:"target"`
	Sources []ArtistSelection `json:"sources"`
}

func (in ArtistMerge) validate() error {
	if len(in.Sources) == 0 || len(in.Sources) > 999 {
		return fail(400, "请选择 2～1000 位歌手进行合并")
	}
	seen := map[string]bool{}
	for _, item := range append([]ArtistSelection{in.Target}, in.Sources...) {
		id := strings.ToLower(item.ID)
		if item.Revision < 1 || len(id) != 36 || uuid.Validate(id) != nil || seen[id] {
			return fail(400, "歌手标识重复或版本无效")
		}
		seen[id] = true
	}
	return nil
}

func (s *Service) mergeArtists(ctx context.Context, in ArtistMerge) (any, error) {
	if e := in.validate(); e != nil {
		return nil, e
	}
	return s.tx(ctx, func(tx store.DBTX) (any, error) {
		if e := s.exec(ctx, tx, "a_lock"); e != nil {
			return nil, e
		}
		target, e := s.artist(ctx, tx, in.Target.ID)
		if e != nil {
			return nil, e
		}
		if target["name_key"] == nil || num(target["active"]) != 1 {
			return nil, fail(409, "保留的歌手档案已不可用")
		}
		targetID := str(target["id"])
		alreadyMerged := 0
		for _, item := range in.Sources {
			source, e := s.artistRecord(ctx, tx, item.ID)
			if e != nil {
				return nil, e
			}
			if str(source["merged_into_id"]) == targetID {
				alreadyMerged++
				continue
			}
			if source["merged_into_id"] != nil || source["name_key"] == nil || num(source["active"]) != 1 || num(source["revision"]) != item.Revision {
				return nil, fail(409, "所选歌手已变化，请刷新后重试")
			}
		}
		// A retry after a lost response can return the already committed result.
		if alreadyMerged == len(in.Sources) {
			return s.artistWithCount(ctx, tx, targetID)
		}
		if alreadyMerged != 0 || num(target["revision"]) != in.Target.Revision {
			return nil, fail(409, "所选歌手已变化，请刷新后重试")
		}
		at := now()
		for _, item := range in.Sources {
			// Keep links one hop deep when a previously merged group is merged again.
			if e = s.exec(ctx, tx, "a_retargetMergedArtists", targetID, item.ID); e != nil {
				return nil, e
			}
			if e = s.cas(ctx, tx, "a_mergeSource", targetID, at, item.ID, item.Revision); e != nil {
				return nil, e
			}
			for _, kind := range []string{"PORTRAIT", "BACKGROUND"} {
				if e = s.exec(ctx, tx, "a_manualImageState", "DORMANT", item.ID, kind); e != nil {
					return nil, e
				}
			}
			if e = s.resolveArtworkItems(ctx, tx, item.ID, "SKIPPED", "歌手已合并，已结束取图", true); e != nil {
				return nil, e
			}
		}
		if e = s.cas(ctx, tx, "a_mergeTarget", at, targetID, in.Target.Revision); e != nil {
			return nil, e
		}
		return s.artistWithCount(ctx, tx, targetID)
	})
}
