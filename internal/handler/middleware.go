package handler

import (
	"errors"
	"net/http"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

func authorization(c *gin.Context) string {
	header := c.GetHeader("Authorization")
	if header == "" && c.GetHeader("x-api-key") != "" {
		return "Bearer " + c.GetHeader("x-api-key")
	}
	return header
}

// PublicAPI defaults to deny for new endpoints. A browser cookie must never
// expand the permissions of a non-admin /v1 request.
func PublicAPI(c *gin.Context) {
	viewer := identity(c)
	if viewer.Role != "admin" {
		scope := ""
		switch c.Request.Method + " " + c.FullPath() {
		case "GET /v1/models":
			c.Next()
			return
		case "POST /v1/images/generations", "POST /v1/images/edits",
			"POST /api/assets/:asset/link", "DELETE /api/assets/:asset/links":
			scope = "image"
		case "POST /v1/responses", "POST /v1/chat/completions", "POST /v1/messages":
			scope = "chat"
		case "POST /v1/audio/speech", "POST /v1/audio/transcriptions":
			scope = "audio"
		}
		// Chat-compatible endpoints can also carry image requests.
		// Enabling the switch alone must not grant any chat endpoint.
		if scope == "" || !viewer.MayCall(scope) || (scope == "chat" && !viewer.HasChatGrant()) {
			c.AbortWithStatusJSON(403, gin.H{"detail": gin.H{"error": "当前密钥未开放这类外部 API。"}})
			return
		}
	}
	c.Next()
}

// Bind private workspace calls to both the signed login session and the
// same user's bearer credential. Neither one alone authorizes the studio.
func Studio(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		viewer := identity(c)
		if viewer.Role != "admin" {
			cookie, _ := c.Cookie("chatgpt2api_session")
			session, err := auth.SessionIdentity(c.Request.Context(), cookie)
			if err != nil || session.ID != viewer.ID {
				c.Header("X-Studio-Login", "required")
				c.AbortWithStatusJSON(401, gin.H{"detail": gin.H{"error": "请重新登录创作台。"}})
				return
			}
		}
		c.Next()
	}
}

func Identity(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity, err := auth.Authenticate(c.Request.Context(), authorization(c), true)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"detail": gin.H{"error": service.ErrUnauthorized.Error()}})
			return
		}
		c.Set("identity", identity)
		c.Next()
	}
}

func Admin(c *gin.Context) {
	identity, exists := c.Get("identity")
	if !exists || identity.(service.Identity).Role != "admin" {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"detail": gin.H{"error": "需要管理员权限才能执行这个操作"}})
		return
	}
	c.Next()
}

func LimitBody(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, cfg.MaxUploadMB<<20)
		c.Next()
	}
}

func CORS(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "*")
	c.Header("Access-Control-Allow-Methods", "*")
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

func identity(c *gin.Context) service.Identity {
	value, _ := c.Get("identity")
	return value.(service.Identity)
}

func writeResult(c *gin.Context, value any, err error) {
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

// statusUpstreamFailed answers failures of ChatGPT or another upstream.
// It is 503, not 502, because Cloudflare replaces an origin 502 body with
// its own error page and the client would never see the real reason.
const statusUpstreamFailed = http.StatusServiceUnavailable

func writeError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"detail": gin.H{"error": err.Error()}})
}

func reserveCall(c *gin.Context, call *service.CallLog, audio bool) bool {
	if err := call.Reserve(c.Request.Context(), audio); err != nil {
		call.Save("额度检查失败", "failed", gin.H{"error": err.Error()})
		if errors.Is(err, repository.ErrCallLimit) {
			writeError(c, 429, err)
		} else {
			writeError(c, 500, errors.New("暂时无法核对额度"))
		}
		return false
	}
	return true
}
