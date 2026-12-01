package metadata

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

func (s *Service) PendingReviewCount(ctx context.Context) (int64, error) {
	row, err := s.row(ctx, s.db, "meta-reviewCount", nil)
	return number(row["total"]), err
}

// CoverCacheBytes counts downloaded covers and derived thumbnails. Uploaded
// and formal artwork live outside these disposable files.
func (s *Service) CoverCacheBytes(ctx context.Context) (int64, error) {
	var total int64
	for _, location := range []struct{ path, extension string }{
		{s.cfg.MetadataCachePath, ".image"},
		{filepath.Join(s.cfg.MetadataCachePath, "thumbnails"), ".png"},
	} {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		entries, err := os.ReadDir(location.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != location.extension {
				continue
			}
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return 0, err
			}
			total += info.Size()
		}
	}
	return total, nil
}
