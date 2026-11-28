package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/handler/seo"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/llm"
)

func (h *Handler) ListArticles(c *gin.Context) {
	p := pageQuery(c)
	items, total, err := h.repos.Articles.List(repository.ArticleFilter{
		SiteID:   uintQuery(c, "site_id"),
		Status:   c.Query("status"),
		Category: c.Query("category"),
		Query:    strings.TrimSpace(c.Query("q")),
		Page:     p,
	})
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, pageResult(items, total, p))
}

func (h *Handler) GetArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	a, err := h.repos.Articles.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	c.JSON(http.StatusOK, a)
}

func (h *Handler) UpdateArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Title           string        `json:"title"`
		Slug            string        `json:"slug"`
		MetaDescription string        `json:"meta_description"`
		ContentMarkdown string        `json:"content_markdown"`
		CoverImageURL   string        `json:"cover_image_url"`
		FAQJSON         model.FAQList `json:"faq_json"`
		Category        string        `json:"category"`
		Tags            string        `json:"tags"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	a, err := h.repos.Articles.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	if t := strings.TrimSpace(in.Title); t != "" {
		a.Title = t
	}
	if slug := llm.Slugify(in.Slug); slug != "" && slug != a.Slug {
		if exists, err := h.repos.Articles.SlugExists(a.SiteID, slug); err != nil {
			serverError(c, err)
			return
		} else if exists {
			fail(c, http.StatusConflict, "slug already exists on this site")
			return
		}
		a.Slug = slug
	}
	a.MetaDescription = strings.TrimSpace(in.MetaDescription)
	a.CoverImageURL = strings.TrimSpace(in.CoverImageURL)
	a.Category = strings.TrimSpace(in.Category)
	a.Tags = llm.NormalizeTags(strings.Split(in.Tags, ","), 10)
	faqs := make(model.FAQList, 0, len(in.FAQJSON))
	for _, f := range in.FAQJSON {
		if strings.TrimSpace(f.Question) != "" && strings.TrimSpace(f.Answer) != "" {
			faqs = append(faqs, model.FAQ{Question: strings.TrimSpace(f.Question), Answer: strings.TrimSpace(f.Answer)})
		}
	}
	a.FAQJSON = faqs
	if in.ContentMarkdown != "" {
		html, err := llm.RenderMarkdown(in.ContentMarkdown)
		if err != nil {
			fail(c, http.StatusBadRequest, "markdown render failed: "+err.Error())
			return
		}
		a.ContentMarkdown, a.ContentHTML = in.ContentMarkdown, html
	}
	if err := h.repos.Articles.Save(a); err != nil {
		dbError(c, err)
		return
	}
	h.svc.InvalidateSite(a.SiteID)
	c.JSON(http.StatusOK, a)
}

func (h *Handler) DeleteArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	a, err := h.repos.Articles.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	if err := h.repos.Articles.Delete(id); err != nil {
		serverError(c, err)
		return
	}
	// Let the keyword be generated again.
	if a.KeywordID > 0 {
		_ = h.repos.Keywords.SetStatus(a.KeywordID, model.KeywordPending, "")
	}
	h.svc.InvalidateSite(a.SiteID)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) PublishArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := h.svc.Publish(c.Request.Context(), id); err != nil {
		dbError(c, err)
		return
	}
	a, _ := h.repos.Articles.Get(id)
	c.JSON(http.StatusOK, a)
}

func (h *Handler) UnpublishArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := h.svc.Unpublish(id); err != nil {
		dbError(c, err)
		return
	}
	a, _ := h.repos.Articles.Get(id)
	c.JSON(http.StatusOK, a)
}

func (h *Handler) BatchPublishArticles(c *gin.Context) {
	var in struct {
		IDs []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.IDs) == 0 {
		fail(c, http.StatusBadRequest, "ids are required")
		return
	}
	published := 0
	for _, id := range in.IDs {
		if err := h.svc.Publish(c.Request.Context(), id); err == nil {
			published++
		}
	}
	c.JSON(http.StatusOK, gin.H{"published": published})
}

// PushArticle re-submits a published article to the search engines.
func (h *Handler) PushArticle(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	a, err := h.repos.Articles.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	if a.Status != model.ArticlePublished {
		fail(c, http.StatusBadRequest, "only published articles can be pushed")
		return
	}
	if err := h.svc.RequestPush(c.Request.Context(), id); err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"queued": true})
}

// ArticlePreviewURL returns a signed link rendering the article (any status)
// with its site's theme or the theme given in ?theme=.
func (h *Handler) ArticlePreviewURL(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Articles.Get(id); err != nil {
		dbError(c, err)
		return
	}
	theme := strings.TrimSpace(c.Query("theme"))
	if theme != "" && !h.themeExists(theme) {
		fail(c, http.StatusBadRequest, "unknown theme: "+theme)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": seo.PreviewPath(h.cfg.JWTSecret, id, theme, time.Now())})
}

// GenerateSocial (re)generates the multi-platform social pack of an article
// synchronously. Live articles are also delivered to the site webhook.
func (h *Handler) GenerateSocial(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Articles.Get(id); err != nil {
		dbError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Minute)
	defer cancel()
	pack, err := h.svc.GenerateSocial(ctx, id)
	switch {
	case errors.Is(err, llm.ErrNotConfigured):
		fail(c, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		log.Printf("[api] generate social for article #%d: %v", id, err)
		fail(c, http.StatusBadGateway, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"social": pack})
}

func (h *Handler) ListPushLogs(c *gin.Context) {
	logs, err := h.repos.PushLogs.List(uintQuery(c, "site_id"), uintQuery(c, "article_id"), intQuery(c, "limit", 50))
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": logs})
}
