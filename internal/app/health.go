package app

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// readyz is the readiness probe: the process can serve traffic only when the
// database (and Redis, when configured) answers. /healthz stays a pure
// liveness check and must not call these dependencies.
func (a *App) readyz(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	out := gin.H{"status": "ok", "db": "ok", "redis": "skipped"}
	ready := true

	sqlDB, err := a.Repos.DB.DB()
	if err != nil || sqlDB.PingContext(ctx) != nil {
		out["db"] = "fail"
		ready = false
	}

	if a.Cfg.RedisAddr != "" {
		rdb := redis.NewClient(&redis.Options{
			Addr:     a.Cfg.RedisAddr,
			Password: a.Cfg.RedisPassword,
			DB:       a.Cfg.RedisDB,
		})
		defer rdb.Close()
		if err := rdb.Ping(ctx).Err(); err != nil {
			out["redis"] = "fail"
			ready = false
		} else {
			out["redis"] = "ok"
		}
	}

	if !ready {
		out["status"] = "fail"
		c.JSON(http.StatusServiceUnavailable, out)
		return
	}
	c.JSON(http.StatusOK, out)
}
