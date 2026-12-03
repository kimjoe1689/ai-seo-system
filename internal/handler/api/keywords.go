package api

import (
	"context"
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/kwclean"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
)

func normalizeIntent(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), model.IntentCommercial) {
		return model.IntentCommercial
	}
	return model.IntentInformational
}

func cleanKeyword(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func (h *Handler) ListKeywords(c *gin.Context) {
	p := pageQuery(c)
	items, total, err := h.repos.Keywords.List(repository.KeywordFilter{
		SiteID:       uintQuery(c, "site_id"),
		Status:       c.Query("status"),
		Intent:       c.Query("intent"),
		ClusterGroup: c.Query("cluster_group"),
		Query:        strings.TrimSpace(c.Query("q")),
		Page:         p,
	})
	if err != nil {
		serverError(c, err)
		return
	}
	counts, _ := h.repos.Keywords.CountByStatus(uintQuery(c, "site_id"))
	res := pageResult(items, total, p)
	res["status_counts"] = counts
	c.JSON(http.StatusOK, res)
}

type keywordInput struct {
	SiteID       uint   `json:"site_id"`
	Keyword      string `json:"keyword"`
	Intent       string `json:"intent"`
	ClusterGroup string `json:"cluster_group"`
	Priority     int    `json:"priority"`
}

func (h *Handler) requireSite(c *gin.Context, id uint) (*model.Site, bool) {
	if id == 0 {
		fail(c, http.StatusBadRequest, "site_id is required")
		return nil, false
	}
	s, err := h.repos.Sites.Get(id)
	if err != nil {
		fail(c, http.StatusBadRequest, "site not found")
		return nil, false
	}
	return s, true
}

func (h *Handler) CreateKeyword(c *gin.Context) {
	var in keywordInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if _, ok := h.requireSite(c, in.SiteID); !ok {
		return
	}
	kw := cleanKeyword(in.Keyword)
	if kw == "" {
		fail(c, http.StatusBadRequest, "keyword is required")
		return
	}
	k := &model.Keyword{
		SiteID: in.SiteID, Keyword: kw, Intent: normalizeIntent(in.Intent),
		ClusterGroup: strings.TrimSpace(in.ClusterGroup), Priority: in.Priority, Status: model.KeywordPending,
	}
	if err := h.repos.DB.Create(k).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(http.StatusCreated, k)
}

// ImportKeywords accepts either a multipart upload (field "file", CSV or one
// keyword per line) or JSON {"site_id":1,"text":"kw1\nkw2"}.
// CSV columns: keyword[,intent[,cluster_group[,priority]]]
func (h *Handler) ImportKeywords(c *gin.Context) {
	var (
		siteID                uint
		defIntent, defCluster string
		reader                io.Reader
		autoCluster           = true
	)
	if strings.HasPrefix(c.ContentType(), "multipart/") {
		n, _ := strconv.ParseUint(c.PostForm("site_id"), 10, 64)
		siteID = uint(n)
		defIntent, defCluster = c.PostForm("intent"), c.PostForm("cluster_group")
		if v := c.PostForm("auto_cluster"); v == "0" || strings.EqualFold(v, "false") {
			autoCluster = false
		}
		fh, err := c.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, "file is required")
			return
		}
		if fh.Size > 5<<20 {
			fail(c, http.StatusRequestEntityTooLarge, "file too large (max 5MB)")
			return
		}
		f, err := fh.Open()
		if err != nil {
			serverError(c, err)
			return
		}
		defer f.Close()
		reader = f
	} else {
		var in struct {
			SiteID       uint   `json:"site_id"`
			Text         string `json:"text"`
			Intent       string `json:"intent"`
			ClusterGroup string `json:"cluster_group"`
			AutoCluster  *bool  `json:"auto_cluster"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, "invalid request body")
			return
		}
		siteID, defIntent, defCluster = in.SiteID, in.Intent, in.ClusterGroup
		reader = strings.NewReader(in.Text)
		if in.AutoCluster != nil {
			autoCluster = *in.AutoCluster
		}
	}
	site, ok := h.requireSite(c, siteID)
	if !ok {
		return
	}

	blacklist := kwclean.ParseBlacklist(h.repos.Settings.GetOr(scheduler.KeyKeywordBlacklist, ""))
	items, lines, blocked, err := ParseKeywordCSV(reader, siteID, defIntent, defCluster, autoCluster, blacklist)
	if err != nil {
		fail(c, http.StatusBadRequest, "cannot parse input: "+err.Error())
		return
	}
	inserted, err := h.repos.Keywords.BulkCreate(items)
	if err != nil {
		serverError(c, err)
		return
	}
	// Seed topic hubs for newly imported clusters (best-effort).
	seen := map[string]string{}
	for _, k := range items {
		if k.ClusterGroup == "" {
			continue
		}
		seen[k.ClusterGroup] = k.Vertical
	}
	for cluster, vertical := range seen {
		_ = h.svc.EnsureTopic(c.Request.Context(), site, cluster, vertical)
	}
	c.JSON(http.StatusOK, gin.H{
		"total_lines": lines, "parsed": len(items), "inserted": inserted,
		"skipped": int64(len(items)) - inserted, "blocked": blocked,
	})
}

// ParseKeywordCSV parses keyword lists (CSV with optional header, or plain
// text with one keyword per line), de-duplicates, optionally auto-clusters,
// and drops blacklisted terms. The blocked count is returned separately.
func ParseKeywordCSV(r io.Reader, siteID uint, defIntent, defCluster string, autoCluster bool, blacklist []string) ([]model.Keyword, int, int, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, 0, 0, err
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	cr := csv.NewReader(strings.NewReader(text))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true

	var out []model.Keyword
	seen := map[string]bool{}
	lines, blocked := 0, 0
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, lines, blocked, err
		}
		lines++
		if len(rec) == 0 {
			continue
		}
		kw := kwclean.NormalizeKeyword(cleanKeyword(rec[0]))
		if kw == "" {
			continue
		}
		if lines == 1 && strings.EqualFold(kw, "keyword") {
			continue // header row
		}
		if kwclean.Blocked(kw, blacklist) {
			blocked++
			continue
		}
		key := strings.ToLower(kw)
		if seen[key] {
			continue
		}
		seen[key] = true

		k := model.Keyword{SiteID: siteID, Keyword: kw, Intent: normalizeIntent(defIntent), ClusterGroup: strings.TrimSpace(defCluster), Status: model.KeywordPending}
		if len(rec) > 1 && strings.TrimSpace(rec[1]) != "" {
			k.Intent = normalizeIntent(rec[1])
		}
		if len(rec) > 2 && strings.TrimSpace(rec[2]) != "" {
			k.ClusterGroup = strings.TrimSpace(rec[2])
		}
		if len(rec) > 3 {
			if n, err := strconv.Atoi(strings.TrimSpace(rec[3])); err == nil {
				k.Priority = n
			}
		}
		k.ClusterGroup, k.Vertical = kwclean.Enrich(kw, k.ClusterGroup, k.Vertical, autoCluster)
		out = append(out, k)
	}
	return out, lines, blocked, nil
}

// ExpandKeywords asks the LLM to fission a seed keyword into long-tail keywords.
func (h *Handler) ExpandKeywords(c *gin.Context) {
	var in struct {
		SiteID       uint   `json:"site_id"`
		Seed         string `json:"seed"`
		Count        int    `json:"count"`
		Intent       string `json:"intent"`
		ClusterGroup string `json:"cluster_group"`
		Save         *bool  `json:"save"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	site, ok := h.requireSite(c, in.SiteID)
	if !ok {
		return
	}
	seed := cleanKeyword(in.Seed)
	if seed == "" {
		fail(c, http.StatusBadRequest, "seed is required")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	expanded, err := h.svc.Generator().ExpandKeywords(ctx, seed, site.Language, in.Count, in.Intent, site.Profile())
	if err != nil {
		fail(c, http.StatusBadGateway, err.Error())
		return
	}

	items := make([]model.Keyword, 0, len(expanded))
	for _, e := range expanded {
		cluster := strings.TrimSpace(in.ClusterGroup)
		if cluster == "" {
			cluster = e.Cluster
		}
		if cluster == "" {
			cluster = seed
		}
		items = append(items, model.Keyword{
			SiteID: site.ID, Keyword: e.Keyword, Intent: normalizeIntent(e.Intent),
			ClusterGroup: cluster, Status: model.KeywordPending,
		})
	}
	var inserted int64
	if in.Save == nil || *in.Save {
		if inserted, err = h.repos.Keywords.BulkCreate(items); err != nil {
			serverError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"generated": len(items), "inserted": inserted, "items": items})
}

// ExpandDramaTitles turns 1..N short-drama titles into high-intent long-tail
// keywords for the site's market (cn / global), deduplicated case-insensitively.
func ExpandDramaTitles(titles []string, siteID uint, market, clusterGroup string, priority int) ([]model.Keyword, int) {
	var out []model.Keyword
	seenTitle := map[string]bool{}
	seenKW := map[string]bool{}
	cleanTitles := 0

	add := func(kw, intent, cluster string) {
		kw = cleanKeyword(kw)
		if kw == "" {
			return
		}
		key := strings.ToLower(kw)
		if seenKW[key] {
			return
		}
		seenKW[key] = true
		out = append(out, model.Keyword{
			SiteID:       siteID,
			Keyword:      kw,
			Intent:       intent,
			ClusterGroup: cluster,
			Priority:     priority,
			Status:       model.KeywordPending,
		})
	}

	for _, raw := range titles {
		t := cleanKeyword(raw)
		if market == model.MarketCN {
			t = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "《"), "》"))
		}
		if t == "" {
			continue
		}
		tKey := strings.ToLower(t)
		if seenTitle[tKey] {
			continue
		}
		seenTitle[tKey] = true
		cleanTitles++

		cluster := strings.TrimSpace(clusterGroup)
		if cluster == "" {
			cluster = t
		}
		if market == model.MarketCN {
			add("《"+t+"》大结局是什么", model.IntentInformational, cluster)
			add("《"+t+"》剧情介绍", model.IntentInformational, cluster)
			add("《"+t+"》演员表男女主是谁", model.IntentInformational, cluster)
			add("《"+t+"》全集分集剧情", model.IntentInformational, cluster)
		} else {
			add("where to watch "+t+" full episodes", model.IntentCommercial, cluster)
			add(t+" ending explained", model.IntentInformational, cluster)
			add(t+" cast and characters", model.IntentInformational, cluster)
			add(t+" review and plot", model.IntentInformational, cluster)
		}
	}
	return out, cleanTitles
}

// ExpandDramaKeywords batch-generates preset high-intent drama keywords from
// one or more drama titles (one per line) and inserts them with deduplication.
func (h *Handler) ExpandDramaKeywords(c *gin.Context) {
	var in struct {
		SiteID       uint     `json:"site_id"`
		Titles       []string `json:"titles"`
		Text         string   `json:"text"`
		ClusterGroup string   `json:"cluster_group"`
		Priority     int      `json:"priority"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	site, ok := h.requireSite(c, in.SiteID)
	if !ok {
		return
	}
	titles := append([]string(nil), in.Titles...)
	if in.Text != "" {
		titles = append(titles, strings.Split(in.Text, "\n")...)
	}
	market := site.Market()
	items, titleCount := ExpandDramaTitles(titles, site.ID, market, in.ClusterGroup, in.Priority)
	if len(items) == 0 {
		fail(c, http.StatusBadRequest, "at least one drama title is required")
		return
	}
	inserted, err := h.repos.Keywords.BulkCreate(items)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"market":    market,
		"titles":    titleCount,
		"generated": len(items),
		"inserted":  inserted,
		"skipped":   int64(len(items)) - inserted,
	})
}

// GenerateKeywords queues article generation for selected keywords, or for the
// top-priority pending keywords of a site.
func (h *Handler) GenerateKeywords(c *gin.Context) {
	var in struct {
		IDs         []uint `json:"ids"`
		SiteID      uint   `json:"site_id"`
		Count       int    `json:"count"`
		AutoPublish bool   `json:"auto_publish"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	ids := in.IDs
	if len(ids) == 0 {
		if _, ok := h.requireSite(c, in.SiteID); !ok {
			return
		}
		n := in.Count
		if n <= 0 || n > 100 {
			n = 5
		}
		pending, err := h.repos.Keywords.PickPending(in.SiteID, n)
		if err != nil {
			serverError(c, err)
			return
		}
		for _, k := range pending {
			ids = append(ids, k.ID)
		}
	}
	if len(ids) > 200 {
		fail(c, http.StatusBadRequest, "at most 200 keywords per request")
		return
	}
	queued, err := h.svc.QueueGeneration(c.Request.Context(), ids, in.AutoPublish)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"queued": queued, "requested": len(ids)})
}

func (h *Handler) UpdateKeyword(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Keyword      *string `json:"keyword"`
		Intent       *string `json:"intent"`
		ClusterGroup *string `json:"cluster_group"`
		Priority     *int    `json:"priority"`
		Status       *string `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	k, err := h.repos.Keywords.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	if in.Keyword != nil {
		if kw := cleanKeyword(*in.Keyword); kw != "" {
			k.Keyword = kw
		}
	}
	if in.Intent != nil {
		k.Intent = normalizeIntent(*in.Intent)
	}
	if in.ClusterGroup != nil {
		k.ClusterGroup = strings.TrimSpace(*in.ClusterGroup)
	}
	if in.Priority != nil {
		k.Priority = *in.Priority
	}
	if in.Status != nil {
		// Only allow resetting a keyword so it can be generated again.
		if *in.Status != model.KeywordPending {
			fail(c, http.StatusBadRequest, "status can only be reset to pending")
			return
		}
		k.Status, k.ErrorMsg = model.KeywordPending, ""
	}
	if err := h.repos.Keywords.Save(k); err != nil {
		dbError(c, err)
		return
	}
	c.JSON(http.StatusOK, k)
}

func (h *Handler) DeleteKeyword(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := h.repos.Keywords.Delete(id); err != nil {
		dbError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) BatchDeleteKeywords(c *gin.Context) {
	var in struct {
		IDs []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.IDs) == 0 {
		fail(c, http.StatusBadRequest, "ids are required")
		return
	}
	n, err := h.repos.Keywords.DeleteMany(in.IDs)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": n})
}
