package handler

import (
	"net/http"

	"github.com/ZaunEkko/chatgpt2api/internal/update"
	"github.com/gin-gonic/gin"
)

func RegisterUpdates(admin *gin.RouterGroup, m *update.Manager, restart func()) {
	admin.GET("/updates", func(c *gin.Context) {
		release, err := m.Latest(c.Request.Context(), c.Query("refresh") == "true")
		result := gin.H{"current": m.Current, "latest": release.Version, "notes": release.Notes, "pending": m.Pending(), "available": m.Available(release), "newer": m.IsNewer(release.Version)}
		if err != nil {
			result["error"] = err.Error()
			if until := update.RetryAt(err); !until.IsZero() {
				result["retry_at"] = until.UnixMilli()
			}
		}
		c.JSON(http.StatusOK, result)
	})
	type target struct {
		Version string `json:"version" binding:"required"`
	}
	admin.POST("/updates/download", func(c *gin.Context) {
		var body target
		if c.ShouldBindJSON(&body) != nil {
			c.AbortWithStatus(400)
			return
		}
		r, err := m.Stage(c.Request.Context(), body.Version)
		if err != nil {
			writeError(c, 409, err)
			return
		}
		c.JSON(200, gin.H{"pending": r.Version})
	})
	admin.POST("/updates/restart", func(c *gin.Context) {
		var body target
		if c.ShouldBindJSON(&body) != nil {
			c.AbortWithStatus(400)
			return
		}
		if err := m.ReserveRestart(body.Version); err != nil {
			writeError(c, 409, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"restarting": true, "version": body.Version})
		c.Writer.Flush()
		restart()
	})
}
