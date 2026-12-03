package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/blueprint"
	"github.com/woo/ai-seo-system/internal/service/kwclean"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
)

func (h *Handler) ListBlueprints(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": blueprint.List()})
}

type applyBlueprintInput struct {
	Blueprint string `json:"blueprint"`
	Domain    string `json:"domain"`
	Name      string `json:"name"`
	CTAURL    string `json:"cta_url"`
	CTATitle  string `json:"cta_title"`
	Keywords  string `json:"keywords"`
}

func (h *Handler) ApplyBlueprint(c *gin.Context) {
	var in applyBlueprintInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	bp, err := blueprint.Get(in.Blueprint)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	domain := cleanDomain(in.Domain)
	if domain == "" {
		fail(c, http.StatusBadRequest, "domain is required")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = domain
	}
	cta := strings.TrimSpace(in.CTAURL)
	if cta != "" {
		if u, err := url.Parse(cta); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail(c, http.StatusBadRequest, "cta_url must be an absolute http(s) URL")
			return
		}
	}

	key := make([]byte, 16)
	_, _ = rand.Read(key)
	site := &model.Site{
		Domain: domain, Name: name, IndexNowKey: hex.EncodeToString(key),
		CTAURL: cta, CTATitle: strings.TrimSpace(in.CTATitle),
	}
	blueprint.ApplyToSite(site, bp)
	if err := h.repos.Sites.Create(site); err != nil {
		dbError(c, err)
		return
	}
	h.cache.DeletePrefix(middleware.HostCachePrefix)

	blacklist := kwclean.ParseBlacklist(h.repos.Settings.GetOr(scheduler.KeyKeywordBlacklist, ""))
	items, lines, blocked, err := ParseKeywordCSV(strings.NewReader(in.Keywords), site.ID, model.IntentInformational, "", true, blacklist)
	if err != nil {
		fail(c, http.StatusBadRequest, "keywords: "+err.Error())
		return
	}
	inserted, err := h.repos.Keywords.BulkCreate(items)
	if err != nil {
		serverError(c, err)
		return
	}
	seen := map[string]string{}
	for _, k := range items {
		if k.ClusterGroup != "" {
			seen[k.ClusterGroup] = k.Vertical
		}
	}
	topics := 0
	for cluster, vertical := range seen {
		if err := h.svc.EnsureTopic(c.Request.Context(), site, cluster, vertical); err == nil {
			topics++
		}
	}
	// Kick the drip queue for the new site.
	h.svc.RunTickAsync()

	c.JSON(http.StatusCreated, gin.H{
		"site":              redactSite(*site),
		"blueprint":         bp.ID,
		"keywords_lines":    lines,
		"keywords_parsed":   len(items),
		"keywords_inserted": inserted,
		"keywords_blocked":  blocked,
		"topics":            topics,
	})
}
