// Package api implements the REST API (/api/v1) used by the React admin console.
package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
)

// ThemeLister tells the API which front-end themes exist on disk.
type ThemeLister interface {
	ThemeNames() ([]string, error)
}

type Handler struct {
	cfg    *config.Config
	repos  *repository.Repos
	cache  *cache.Cache
	svc    *scheduler.Service
	themes ThemeLister
	guard  *middleware.LoginGuard
}

func New(cfg *config.Config, repos *repository.Repos, c *cache.Cache, svc *scheduler.Service, themes ThemeLister) *Handler {
	return &Handler{cfg: cfg, repos: repos, cache: c, svc: svc, themes: themes, guard: middleware.DefaultLoginGuard()}
}

// Register mounts /api/v1.
func (h *Handler) Register(r *gin.Engine) {
	v1 := r.Group("/api/v1")
	v1.POST("/auth/login", h.Login)

	auth := v1.Group("", middleware.JWTAuth(h.cfg.JWTSecret, h.tokenValid))
	auth.GET("/auth/me", h.Me)
	auth.POST("/auth/password", h.ChangePassword)
	auth.POST("/auth/logout", h.Logout)

	auth.GET("/themes", h.Themes)
	auth.GET("/prompt-profiles", h.PromptProfiles)

	auth.GET("/blueprints", h.ListBlueprints)
	auth.POST("/blueprints/apply", h.ApplyBlueprint)

	auth.GET("/sites", h.ListSites)
	auth.POST("/sites", h.CreateSite)
	auth.GET("/sites/:id", h.GetSite)
	auth.PUT("/sites/:id", h.UpdateSite)
	auth.DELETE("/sites/:id", h.DeleteSite)
	auth.POST("/sites/:id/test-webhook", h.TestWebhook)
	auth.GET("/sites/:id/webhook-logs", h.ListWebhookLogs)
	auth.POST("/sites/:id/push-urls", h.PushSiteURLs)
	auth.POST("/sites/:id/backfill-covers", h.BackfillSiteCovers)
	auth.POST("/sites/:id/retry-failed-keywords", h.RetryFailedKeywords)

	auth.GET("/keywords", h.ListKeywords)
	auth.POST("/keywords", h.CreateKeyword)
	auth.POST("/keywords/import", h.ImportKeywords)
	auth.POST("/keywords/expand", h.ExpandKeywords)
	auth.POST("/keywords/expand-drama", h.ExpandDramaKeywords)
	auth.POST("/keywords/generate", h.GenerateKeywords)
	auth.POST("/keywords/batch-delete", h.BatchDeleteKeywords)
	auth.PUT("/keywords/:id", h.UpdateKeyword)
	auth.DELETE("/keywords/:id", h.DeleteKeyword)

	auth.GET("/articles", h.ListArticles)
	auth.POST("/articles/batch-publish", h.BatchPublishArticles)
	auth.GET("/articles/:id", h.GetArticle)
	auth.PUT("/articles/:id", h.UpdateArticle)
	auth.DELETE("/articles/:id", h.DeleteArticle)
	auth.POST("/articles/:id/publish", h.PublishArticle)
	auth.POST("/articles/:id/unpublish", h.UnpublishArticle)
	auth.POST("/articles/:id/push", h.PushArticle)
	auth.GET("/articles/:id/preview-url", h.ArticlePreviewURL)
	auth.POST("/articles/:id/generate-social", h.GenerateSocial)
	auth.GET("/push-logs", h.ListPushLogs)

	auth.GET("/settings", h.GetSettings)
	auth.PUT("/settings", h.UpdateSettings)
	auth.POST("/settings/llm/test", h.TestLLM)

	auth.GET("/dashboard/overview", h.DashboardOverview)
	auth.GET("/dashboard/articles", h.DashboardArticles)
	auth.GET("/dashboard/bots", h.DashboardBots)
	auth.GET("/dashboard/top-pages", h.DashboardTopPages)
	auth.GET("/dashboard/bot-logs", h.DashboardBotLogs)
	auth.POST("/scheduler/run", h.RunScheduler)
}

// ---------- helpers ----------

func fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"error": msg})
}

func serverError(c *gin.Context, err error) {
	log.Printf("[api] %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	fail(c, http.StatusInternalServerError, "internal error")
}

// dbError maps gorm errors to HTTP responses.
func dbError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(c, http.StatusNotFound, "not found")
	case isDuplicate(err):
		fail(c, http.StatusConflict, "already exists")
	default:
		serverError(c, err)
	}
}

func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "unique constraint") || strings.Contains(m, "duplicate key") || strings.Contains(m, "constraint failed: unique")
}

func idParam(c *gin.Context) (uint, bool) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || n == 0 {
		fail(c, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return uint(n), true
}

func uintQuery(c *gin.Context, key string) uint {
	n, _ := strconv.ParseUint(c.Query(key), 10, 64)
	return uint(n)
}

func intQuery(c *gin.Context, key string, def int) int {
	if v := c.Query(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func pageQuery(c *gin.Context) repository.Page {
	return repository.Page{Page: intQuery(c, "page", 1), PageSize: intQuery(c, "page_size", 20)}.Normalize()
}

func pageResult(items any, total int64, p repository.Page) gin.H {
	return gin.H{"items": items, "total": total, "page": p.Page, "page_size": p.PageSize}
}

// ---------- auth ----------

type loginInput struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *Handler) Login(c *gin.Context) {
	var in loginInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "username and password are required")
		return
	}
	username := strings.TrimSpace(in.Username)
	ip := c.ClientIP()
	if wait := h.guard.Blocked(ip, username); wait > 0 {
		secs := int(wait / time.Second)
		if wait%time.Second != 0 {
			secs++
		}
		c.Header("Retry-After", strconv.Itoa(secs))
		fail(c, http.StatusTooManyRequests, "too many failed login attempts, try again later")
		return
	}
	u, err := h.repos.Users.GetByUsername(username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
		h.guard.Failure(ip, username)
		fail(c, http.StatusUnauthorized, "invalid username or password")
		return
	}
	h.guard.Success(ip, username)
	token, err := middleware.IssueToken(h.cfg.JWTSecret, u.ID, u.Username, u.TokenVersion, h.cfg.JWTExpire)
	if err != nil {
		serverError(c, err)
		return
	}
	middleware.SetAuthCookie(c, token, h.cfg.JWTExpire)
	// token stays in the JSON body for scripts / tests; the browser console uses the HttpOnly cookie.
	c.JSON(http.StatusOK, gin.H{"token": token, "user": gin.H{"id": u.ID, "username": u.Username}})
}

// tokenValid is the JWTAuth check: the user must still exist and the token
// must carry the current token_version.
func (h *Handler) tokenValid(userID, tokenVersion uint) bool {
	u, err := h.repos.Users.Get(userID)
	return err == nil && u.TokenVersion == tokenVersion
}

// Logout revokes every token issued to the current user.
func (h *Handler) Logout(c *gin.Context) {
	if err := h.repos.Users.RevokeTokens(middleware.UserID(c)); err != nil {
		serverError(c, err)
		return
	}
	middleware.ClearAuthCookie(c)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) Me(c *gin.Context) {
	u, err := h.repos.Users.Get(middleware.UserID(c))
	if err != nil {
		fail(c, http.StatusUnauthorized, "user not found")
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": u.ID, "username": u.Username})
}

func (h *Handler) ChangePassword(c *gin.Context) {
	var in struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required,min=8"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "new password must be at least 8 characters")
		return
	}
	u, err := h.repos.Users.Get(middleware.UserID(c))
	if err != nil {
		fail(c, http.StatusUnauthorized, "user not found")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.OldPassword)) != nil {
		fail(c, http.StatusBadRequest, "old password is incorrect")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		serverError(c, err)
		return
	}
	// Changing the password revokes all earlier tokens (including this one),
	// so hand back a fresh token for the current session.
	if err := h.repos.Users.SetPassword(u.ID, string(hash)); err != nil {
		serverError(c, err)
		return
	}
	u, err = h.repos.Users.Get(u.ID)
	if err != nil {
		serverError(c, err)
		return
	}
	token, err := middleware.IssueToken(h.cfg.JWTSecret, u.ID, u.Username, u.TokenVersion, h.cfg.JWTExpire)
	if err != nil {
		serverError(c, err)
		return
	}
	middleware.SetAuthCookie(c, token, h.cfg.JWTExpire)
	c.JSON(http.StatusOK, gin.H{"ok": true, "token": token})
}

// EnsureAdmin creates the initial admin account from ADMIN_USER / ADMIN_PASSWORD.
func EnsureAdmin(cfg *config.Config, repos *repository.Repos) error {
	n, err := repos.Users.Count()
	if err != nil || n > 0 {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	log.Printf("[init] created admin user %q (change the password after first login)", cfg.AdminUser)
	return repos.Users.Create(&model.User{Username: cfg.AdminUser, PasswordHash: string(hash)})
}

func (h *Handler) Themes(c *gin.Context) {
	names, err := h.themes.ThemeNames()
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": names})
}
