package handler

import (
	"context"
	"errors"
	"strings"

	"github.com/family-flix/api/pkg/r18"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type R18Handler struct {
	BaseHandler
	store *r18.Store
}

func NewR18Handler(store *r18.Store, db *gorm.DB, base_dir, cache_dir, ffmpeg_bin string) *R18Handler {
	return &R18Handler{
		BaseHandler: BaseHandler{
			db:        db,
			baseDir:   base_dir,
			cacheDir:  cache_dir,
			ffmpegBin: ffmpeg_bin,
		},
		store: store,
	}
}

func (handler *R18Handler) Status(ec echo.Context) error {
	c := handler.NewContext(ec)
	if handler.store == nil {
		return ok(c, "", R{"enabled": false, "ready": false, "syncing": false})
	}
	return ok(c, "", handler.store.Status())
}

func (handler *R18Handler) Lookup(ec echo.Context) error {
	c := handler.NewContext(ec)
	if handler.store == nil {
		return fail(c, 503, "R18 本地数据库未启用")
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		return fail(c, 400, "缺少番号或 content_id")
	}
	videos, err := handler.store.Lookup(c.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, r18.ErrNotReady):
			return fail(c, 503, "R18 本地数据库尚未同步完成")
		case errors.Is(err, r18.ErrNotFound):
			return fail(c, 404, "没有匹配的 R18 记录")
		default:
			return fail(c, 500, err.Error())
		}
	}
	return ok(c, "", R{"matches": videos, "total": len(videos)})
}

func (handler *R18Handler) Sync(ec echo.Context) error {
	c := handler.NewContext(ec)
	if _, err := authAdmin(c); err != nil {
		return fail(c, 900, err.Error())
	}
	if handler.store == nil {
		return fail(c, 503, "R18 本地数据库未启用")
	}
	if err := handler.store.StartSync(context.Background()); err != nil {
		if errors.Is(err, r18.ErrSyncInProgress) {
			return fail(c, 409, "R18 数据库正在同步")
		}
		return fail(c, 500, err.Error())
	}
	return ok(c, "已开始同步", handler.store.Status())
}
