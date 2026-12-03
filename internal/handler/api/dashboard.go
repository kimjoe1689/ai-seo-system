package api

import (
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
)

const dayLayout = "2006-01-02"

func daysParam(c *gin.Context) int {
	d := intQuery(c, "days", 14)
	if d < 1 {
		d = 1
	}
	if d > 90 {
		d = 90
	}
	return d
}

// dayRange returns the last n local days (oldest first) as YYYY-MM-DD.
func dayRange(n int) []string {
	now := time.Now()
	out := make([]string, 0, n)
	for i := n - 1; i >= 0; i-- {
		out = append(out, now.AddDate(0, 0, -i).Format(dayLayout))
	}
	return out
}

func (h *Handler) DashboardOverview(c *gin.Context) {
	siteID := uintQuery(c, "site_id")
	sites, _ := h.repos.Sites.Count()
	kwCounts, _ := h.repos.Keywords.CountByStatus(siteID)
	published, _ := h.repos.Articles.CountPublished(siteID)
	today := time.Now().Format(dayLayout)
	botToday := map[string]int64{middleware.BotCategorySearch: 0, middleware.BotCategoryAI: 0, middleware.BotCategoryOther: 0}
	var botTotal int64
	if rows, err := h.repos.BotLogs.CountDayByBot(siteID, today); err == nil {
		for _, r := range rows {
			botToday[middleware.BotCategory(r.Bot)] += r.Count
			botTotal += r.Count
		}
	}

	midnight, _ := time.ParseInLocation(dayLayout, today, time.Local)
	times, _ := h.repos.Articles.PublishedTimes(siteID, midnight)

	var drafts int64
	if siteID > 0 {
		drafts, _ = h.repos.Articles.CountDrafts(siteID)
	} else {
		h.repos.DB.Model(&model.Article{}).Where("status = ?", model.ArticleDraft).Count(&drafts)
	}
	uvToday, _ := h.repos.VisitLogs.CountUV(siteID, today)
	ipHitsToday, _ := h.repos.VisitLogs.SumHits(siteID, today)
	pushRate, pushOK, pushTotal := h.repos.PushLogs.SuccessRate(siteID, midnight)
	coverWith, coverTotal, _ := h.repos.Articles.CoverCoverage(siteID)
	coverRate := 0.0
	if coverTotal > 0 {
		coverRate = float64(coverWith) / float64(coverTotal)
	}
	topics, _ := h.repos.Topics.Count(siteID)

	c.JSON(http.StatusOK, gin.H{
		"sites":                      sites,
		"keywords":                   kwCounts,
		"articles_published":         published,
		"articles_draft":             drafts,
		"articles_today":             len(times),
		"bot_hits_today":             botTotal,
		"bot_hits_by_category_today": botToday,
		"uv_today":                   uvToday,
		"ip_hits_today":              ipHitsToday,
		"ip_goal":                    3500,
		"push_success_rate":          pushRate,
		"push_success_count":         pushOK,
		"push_total":                 pushTotal,
		"cover_with":                 coverWith,
		"cover_total":                coverTotal,
		"cover_rate":                 coverRate,
		"topics":                     topics,
	})
}

// DashboardArticles: published articles per day.
func (h *Handler) DashboardArticles(c *gin.Context) {
	days := daysParam(c)
	list := dayRange(days)
	since, _ := time.ParseInLocation(dayLayout, list[0], time.Local)
	times, err := h.repos.Articles.PublishedTimes(uintQuery(c, "site_id"), since)
	if err != nil {
		serverError(c, err)
		return
	}
	counts := map[string]int{}
	for _, t := range times {
		counts[t.In(time.Local).Format(dayLayout)]++
	}
	type point struct {
		Day   string `json:"day"`
		Count int    `json:"count"`
	}
	out := make([]point, 0, len(list))
	for _, d := range list {
		out = append(out, point{d, counts[d]})
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

// DashboardBots: crawl frequency trend per day, split by bot and by category
// (traditional search engines vs AI / LLM crawlers vs other bots).
// Historical days prefer DailyStat (survives the 7-day BotLog prune); raw
// BotLogs still fill per-bot detail when available.
func (h *Handler) DashboardBots(c *gin.Context) {
	days := daysParam(c)
	list := dayRange(days)
	siteID := uintQuery(c, "site_id")
	rows, err := h.repos.BotLogs.Trend(siteID, list[0])
	if err != nil {
		serverError(c, err)
		return
	}
	perDay := map[string]map[string]int64{}
	totals := map[string]int64{}
	for _, r := range rows {
		if perDay[r.Day] == nil {
			perDay[r.Day] = map[string]int64{}
		}
		perDay[r.Day][r.Bot] += r.Count
		totals[r.Bot] += r.Count
	}
	statByDay := map[string]model.DailyStat{}
	if h.repos.DailyStats != nil {
		if stats, err := h.repos.DailyStats.List(siteID, list[0]); err == nil {
			for _, s := range stats {
				// Multi-site overview: sum into one synthetic row per day.
				cur := statByDay[s.Day]
				cur.Day = s.Day
				cur.BotHits += s.BotHits
				cur.AIBotHits += s.AIBotHits
				statByDay[s.Day] = cur
			}
		}
	}
	newCats := func() map[string]int64 {
		return map[string]int64{middleware.BotCategorySearch: 0, middleware.BotCategoryAI: 0, middleware.BotCategoryOther: 0}
	}
	type point struct {
		Day        string           `json:"day"`
		Total      int64            `json:"total"`
		Bots       map[string]int64 `json:"bots"`
		Categories map[string]int64 `json:"categories"`
	}
	series := make([]point, 0, len(list))
	catTotals := newCats()
	for _, d := range list {
		p := point{Day: d, Bots: perDay[d], Categories: newCats()}
		if p.Bots == nil {
			p.Bots = map[string]int64{}
		}
		if len(p.Bots) > 0 {
			for name, n := range p.Bots {
				p.Total += n
				p.Categories[middleware.BotCategory(name)] += n
				catTotals[middleware.BotCategory(name)] += n
			}
		} else if st, ok := statByDay[d]; ok && st.BotHits > 0 {
			p.Total = st.BotHits
			p.Categories[middleware.BotCategoryAI] = st.AIBotHits
			searchish := st.BotHits - st.AIBotHits
			if searchish < 0 {
				searchish = 0
			}
			p.Categories[middleware.BotCategorySearch] = searchish
			p.Bots["(daily)"] = st.BotHits
			totals["(daily)"] += st.BotHits
			catTotals[middleware.BotCategoryAI] += st.AIBotHits
			catTotals[middleware.BotCategorySearch] += searchish
		}
		series = append(series, p)
	}
	names := make([]string, 0, len(totals))
	categories := make(map[string]string, len(totals))
	for n := range totals {
		names = append(names, n)
		categories[n] = middleware.BotCategory(n)
	}
	sort.Slice(names, func(i, j int) bool { return totals[names[i]] > totals[names[j]] })
	c.JSON(http.StatusOK, gin.H{
		"series": series, "bots": names, "totals": totals,
		"bot_categories": categories, "category_totals": catTotals,
	})
}

func (h *Handler) DashboardTopPages(c *gin.Context) {
	days := daysParam(c)
	limit := intQuery(c, "limit", 20)
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := h.repos.BotLogs.TopPages(uintQuery(c, "site_id"), dayRange(days)[0], limit)
	if err != nil {
		serverError(c, err)
		return
	}
	// Attach the domain for readability in the multi-site view.
	domains := map[uint]string{}
	if sites, err := h.repos.Sites.List(); err == nil {
		for _, s := range sites {
			domains[s.ID] = s.Domain
		}
	}
	type item struct {
		SiteID      uint   `json:"site_id"`
		Domain      string `json:"domain"`
		Path        string `json:"path"`
		Count       int64  `json:"count"`
		LastCrawled string `json:"last_crawled"`
	}
	out := make([]item, 0, len(rows))
	for _, r := range rows {
		out = append(out, item{r.SiteID, domains[r.SiteID], r.Path, r.Count, r.Last})
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) DashboardBotLogs(c *gin.Context) {
	limit := intQuery(c, "limit", 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	logs, err := h.repos.BotLogs.Recent(uintQuery(c, "site_id"), limit)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": logs})
}

// RunScheduler triggers one scheduler tick immediately (publish due drafts, queue generation).
func (h *Handler) RunScheduler(c *gin.Context) {
	if !h.svc.RunTickAsync() {
		fail(c, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"started": true})
}
