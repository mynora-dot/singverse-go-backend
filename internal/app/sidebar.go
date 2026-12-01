package app

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mynora-dot/singverse-go-backend/internal/platform/httpx"
)

func (s *applicationServices) sidebarReviewCount(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	var total int64
	var loaded int
	counts := [...]func(context.Context) (int64, error){
		s.tags.PendingReviewCount, s.curation.PendingReviewCount, s.media.PendingDifferenceCount, s.processing.PendingAudioReviewCount,
	}
	for _, count := range counts {
		if value, err := count(ctx); err == nil {
			total += value
			loaded++
		}
	}
	if loaded == 0 {
		httpx.Error(c, http.StatusServiceUnavailable, "about:blank", "待复核数量暂不可用")
		return
	}
	c.JSON(http.StatusOK, gin.H{"total": total, "partial": loaded < len(counts)})
}

func (s *applicationServices) cacheBreakdown(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	result := gin.H{}
	if audio, video, err := s.processing.CacheMediaBytes(ctx); err == nil {
		result["audioBytes"], result["videoBytes"] = audio, video
	}
	if cover, err := s.tags.CoverCacheBytes(ctx); err == nil {
		result["coverBytes"] = cover
	}
	if len(result) == 0 {
		httpx.Error(c, http.StatusServiceUnavailable, "about:blank", "缓存明细暂不可用")
		return
	}
	c.JSON(http.StatusOK, result)
}
