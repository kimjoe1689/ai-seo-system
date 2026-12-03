package seo

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
)

const (
	pageSize     = 12
	pageCacheTTL = 5 * time.Minute
	sitemapTTL   = 10 * time.Minute
	maxSitemap   = 50000
)

type Handler struct {
	cfg      *config.Config
	repos    *repository.Repos
	cache    *cache.Cache
	renderer *Renderer
}

func New(cfg *config.Config, repos *repository.Repos, c *cache.Cache, r *Renderer) *Handler {
	return &Handler{cfg: cfg, repos: repos, cache: c, renderer: r}
}

// Register wires the public routes on the engine.
func (h *Handler) Register(r *gin.Engine) {
	// Crawlers sometimes probe with HEAD, so every public route answers both.
	read := []string{http.MethodGet, http.MethodHead}
	r.Match(read, "/", h.Home)
	r.Match(read, "/category/:name", h.Category)
	r.Match(read, "/tag/:name", h.Tag)
	r.Match(read, "/post/:slug", h.Article)
	r.Match(read, "/topic/:slug", h.Topic)
	r.Match(read, "/sitemap.xml", h.Sitemap)
	r.Match(read, "/sitemap-:n.xml", h.SitemapPage)
	r.Match(read, "/robots.txt", h.Robots)
	r.Match(read, "/llms.txt", h.LLMsTxt)
	r.Match(read, "/llms-full.txt", h.LLMsFullTxt)
	r.Match(read, "/rss.xml", h.RSS)
	r.Match(read, "/atom.xml", h.Atom)
	r.Match(read, ogDefaultPath, h.OGDefaultImage)
	r.Match(read, "/favicon.ico", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.GET("/api/v1/preview/articles/:id", h.Preview) // signed link, no JWT header needed
	r.NoRoute(h.NotFound)
}

// ---------- view models ----------

type Crumb struct {
	Name string
	URL  string
}

type TagLink struct {
	Name string
	URL  string
}

type ArticleView struct {
	Title       string
	Slug        string
	URL         string
	Description string
	Cover       string
	CoverAlt    string
	Category    string
	CategoryURL string
	TopicURL    string
	TopicTitle  string
	Tags        []TagLink
	PublishedAt time.Time
	UpdatedAt   time.Time
	Content     template.HTML
	FAQs        []model.FAQ

	// Content split around the mid-article CTA (ContentAfter is empty when
	// no CTA is shown or no split point exists).
	ContentBefore template.HTML
	ContentAfter  template.HTML
	TOC           []TOCItem
	Drama         *model.DramaMeta
	ReadMinutes   int
}

// CTABlock is the call-to-action card rendered by the theme's "cta" template.
type CTABlock struct {
	Title    string
	Button   string
	URL      string
	Position string // mid | end
}

// TopicLink is a sidebar / footer entry for a topic hub.
type TopicLink struct {
	Title string
	URL   string
	Count int64
}

type PageData struct {
	Site        *model.Site
	Lang        string
	Title       string
	Description string
	Keywords    string
	Canonical   string
	OGType      string
	OGImage     string
	Robots      string
	BaseURL     string
	H1          string

	Market  string
	Preview bool

	Articles   []ArticleView
	Article    *ArticleView
	Related    []ArticleView
	Trending   []ArticleView // latest published articles, used by "hot list" modules
	HotTopics  []TopicLink   // topic hubs ranked by article count
	Categories []repository.NameCount
	Tags       []repository.NameCount

	CTAMid *CTABlock
	CTAEnd *CTABlock

	CurrentCategory string
	CurrentTag      string

	Page       int
	TotalPages int
	Total      int64
	PrevURL    string
	NextURL    string

	Breadcrumbs []Crumb
	JSONLD      []template.JS
	Year        int

	// personalized pages (CTA links carry the visitor's ad parameters) bypass the page cache.
	personalized bool
}

// T translates a UI string using the site language.
func (p *PageData) T(key string) string { return translate(p.Lang, key) }

// MetaDescription never returns an empty string (social cards need one).
func (p *PageData) MetaDescription() string {
	if p.Description != "" {
		return p.Description
	}
	return siteTitle(p.Site)
}

// SocialTitle is the share-card title: the bare headline on articles.
func (p *PageData) SocialTitle() string {
	if p.Article != nil {
		return p.Article.Title
	}
	return p.Title
}

// ShareImage is the absolute og:image / twitter:image URL, falling back to
// the generated 1200x630 site card so summary_large_image always has an image.
func (p *PageData) ShareImage() string {
	if p.OGImage == "" {
		return p.BaseURL + ogDefaultPath
	}
	return absoluteURL(p.BaseURL, p.OGImage)
}

// ShareImageIsDefault reports whether ShareImage is the generated card (known size).
func (p *PageData) ShareImageIsDefault() bool { return p.OGImage == "" }

// TrackContext is handed to the pixel script (ViewContent / CTA click events).
func (p *PageData) TrackContext() map[string]string {
	ctx := map[string]string{"page": "list", "title": p.SocialTitle()}
	if p.Article != nil {
		ctx["page"] = "article"
		ctx["slug"] = p.Article.Slug
		ctx["category"] = p.Article.Category
	}
	return ctx
}

// absoluteURL resolves root-relative asset paths against the site base URL.
func absoluteURL(base, ref string) string {
	if strings.HasPrefix(ref, "//") {
		return "https:" + ref
	}
	if strings.HasPrefix(ref, "/") {
		return base + ref
	}
	return ref
}

// CategoryURL / TagURL are available to templates for sidebar links.
func (p *PageData) CategoryURL(name string) string { return categoryURL(name) }
func (p *PageData) TagURL(name string) string      { return tagURL(name) }

func categoryURL(name string) string { return "/category/" + url.PathEscape(name) }
func tagURL(name string) string      { return "/tag/" + url.PathEscape(name) }

// ---------- helpers ----------

func (h *Handler) baseURL(c *gin.Context, site *model.Site) string {
	if config.IsLocalDomain(site.Domain) {
		// Keep the dev port (http://localhost:8080) so canonical links work locally.
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		return scheme + "://" + c.Request.Host
	}
	return h.cfg.SiteBaseURL(site.Domain)
}

func (h *Handler) newPage(c *gin.Context, site *model.Site) *PageData {
	base := h.baseURL(c, site)
	return &PageData{
		Site:    site,
		Lang:    site.Language,
		BaseURL: base,
		OGType:  "website",
		Robots:  "index,follow", // max-image-preview:large is a separate tag in _shared/seo.html
		Year:    time.Now().Year(),
		Market:  site.Market(),
	}
}

func (h *Handler) toView(base string, a model.Article, withBody bool) ArticleView {
	v := ArticleView{
		Title:       a.Title,
		Slug:        a.Slug,
		URL:         model.ArticlePath(a.Slug),
		Description: a.MetaDescription,
		Cover:       a.CoverImageURL,
		CoverAlt:    a.Title,
		Category:    a.Category,
		UpdatedAt:   a.UpdatedAt,
	}
	if a.Category != "" {
		v.CategoryURL = categoryURL(a.Category)
		v.CoverAlt = a.Category + " - " + a.Title
		if t, err := h.repos.Topics.GetByCluster(a.SiteID, a.Category); err == nil {
			v.TopicURL = model.TopicPath(t.Slug)
			v.TopicTitle = t.Title
			v.CategoryURL = v.TopicURL
		}
	}
	if a.PublishedAt != nil {
		v.PublishedAt = *a.PublishedAt
	}
	for _, t := range strings.Split(a.Tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			v.Tags = append(v.Tags, TagLink{Name: t, URL: tagURL(t)})
		}
	}
	if withBody {
		v.Content = template.HTML(a.ContentHTML) // generated by goldmark without raw HTML passthrough
		v.ContentBefore = v.Content
		v.FAQs = a.FAQJSON
		v.TOC = extractTOC(a.ContentHTML)
		v.Drama = a.Drama
	}
	return v
}

func (h *Handler) views(base string, list []model.Article) []ArticleView {
	out := make([]ArticleView, 0, len(list))
	for _, a := range list {
		out = append(out, h.toView(base, a, false))
	}
	return out
}

func pageParam(c *gin.Context) int {
	n, _ := strconv.Atoi(c.Query("page"))
	if n < 1 {
		n = 1
	}
	if n > 10000 {
		n = 10000
	}
	return n
}

func pageSuffix(lang string, page int) string {
	if page <= 1 {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(lang), "zh") {
		return fmt.Sprintf(" - 第%d页", page)
	}
	return fmt.Sprintf(" - Page %d", page)
}

func (h *Handler) paginate(p *PageData, basePath string, page int, total int64) {
	p.Page = page
	p.Total = total
	p.TotalPages = int((total + pageSize - 1) / pageSize)
	if p.TotalPages < 1 {
		p.TotalPages = 1
	}
	link := func(n int) string {
		if n <= 1 {
			return basePath
		}
		return basePath + "?page=" + strconv.Itoa(n)
	}
	if page > 1 {
		p.PrevURL = link(page - 1)
	}
	if page < p.TotalPages {
		p.NextURL = link(page + 1)
	}
	p.Canonical = p.BaseURL + link(page)
}

func marshalLD(v any) template.JS {
	b, err := json.Marshal(v) // json.Marshal escapes <, > and & so it is safe inside <script>
	if err != nil {
		return ""
	}
	return template.JS(b)
}

// render renders through the page cache. Only 200 responses are cached.
func (h *Handler) render(c *gin.Context, site *model.Site, page string, data *PageData, status int) {
	var buf bytes.Buffer
	if err := h.renderer.Render(&buf, site.ThemeName, page, data); err != nil {
		log.Printf("[seo] render %s/%s: %v", site.ThemeName, page, err)
		c.String(http.StatusInternalServerError, "template error")
		return
	}
	switch {
	case data.personalized:
		c.Header("Cache-Control", "private, no-store")
	case status == http.StatusOK:
		h.cache.Set(h.pageKey(c, site), buf.Bytes(), pageCacheTTL)
		c.Header("Cache-Control", "public, max-age=300, stale-while-revalidate=600")
	default:
		c.Header("Cache-Control", "no-store")
	}
	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}

func (h *Handler) pageKey(c *gin.Context, site *model.Site) string {
	// Only the path and ?page= influence the output, so junk query strings
	// cannot be used to bloat the cache.
	return cache.SitePrefix(site.ID) + "page:" + c.Request.URL.Path + "|" + strconv.Itoa(pageParam(c))
}

// serveCached writes a cached page if present.
func (h *Handler) serveCached(c *gin.Context, site *model.Site) bool {
	if h.cfg.TemplateReload {
		return false
	}
	if v, ok := h.cache.Get(h.pageKey(c, site)); ok {
		c.Header("Cache-Control", "public, max-age=300, stale-while-revalidate=600")
		c.Header("X-Cache", "HIT")
		c.Data(http.StatusOK, "text/html; charset=utf-8", v.([]byte))
		return true
	}
	return false
}

func (h *Handler) sidebar(site *model.Site, p *PageData) {
	if cats, err := h.repos.Articles.Categories(site.ID); err == nil {
		p.Categories = cats
	}
	if tags, err := h.repos.Articles.Tags(site.ID, 20); err == nil {
		p.Tags = tags
	}
	if list, _, err := h.repos.Articles.ListPublished(repository.ArticleFilter{
		SiteID: site.ID, Page: repository.Page{Page: 1, PageSize: 10},
	}); err == nil {
		p.Trending = h.views(p.BaseURL, list)
	}
	if topics, err := h.repos.Topics.Hot(site.ID, 8); err == nil {
		out := make([]TopicLink, 0, len(topics))
		for _, t := range topics {
			if t.Count <= 0 && t.Slug == "" {
				continue
			}
			out = append(out, TopicLink{
				Title: t.Title,
				URL:   model.TopicPath(t.Slug),
				Count: t.Count,
			})
		}
		p.HotTopics = out
	}
}

// ctaBlocks builds the mid-article and end-of-article CTA cards when the site
// has a CTA URL. The link is injected here, never written by the LLM, so it
// can be changed for every article at once from the site settings.
func (h *Handler) ctaBlocks(site *model.Site, v *ArticleView, lang string, visitor url.Values) (mid, end *CTABlock) {
	if site.CTAURL == "" {
		return nil, nil
	}
	title, button := site.CTATitle, site.CTAButtonText
	if title == "" {
		title = translate(lang, "cta_title")
	}
	if button == "" {
		button = translate(lang, "cta_button")
	}
	block := func(pos string) *CTABlock {
		return &CTABlock{Title: title, Button: button, URL: ctaLink(site.CTAURL, site.Domain, pos, visitor), Position: pos}
	}
	if before, after := splitForCTA(string(v.Content), 0.4); after != "" {
		v.ContentBefore, v.ContentAfter = template.HTML(before), template.HTML(after)
		mid = block("mid")
	}
	return mid, block("end")
}

func siteTitle(site *model.Site) string {
	if site.TDKTitle != "" {
		return site.TDKTitle
	}
	return site.Name
}

// ---------- pages ----------

func (h *Handler) Home(c *gin.Context) {
	site := middleware.GetSite(c)
	if h.serveCached(c, site) {
		return
	}
	page := pageParam(c)
	list, total, err := h.repos.Articles.ListPublished(repository.ArticleFilter{
		SiteID: site.ID, Page: repository.Page{Page: page, PageSize: pageSize},
	})
	if err != nil {
		h.serverError(c, err)
		return
	}
	p := h.newPage(c, site)
	p.Title = siteTitle(site) + pageSuffix(site.Language, page)
	p.Description = site.TDKDescription
	p.Keywords = site.TDKKeywords
	p.H1 = site.Name
	p.Articles = h.views(p.BaseURL, list)
	h.sidebar(site, p)
	h.paginate(p, "/", page, total)
	p.JSONLD = []template.JS{marshalLD(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "WebSite",
		"name":       site.Name,
		"url":        p.BaseURL + "/",
		"inLanguage": site.Language,
	})}
	h.render(c, site, "index", p, http.StatusOK)
}

func (h *Handler) Category(c *gin.Context) {
	site := middleware.GetSite(c)
	name := c.Param("name")
	if h.serveCached(c, site) {
		return
	}
	page := pageParam(c)
	list, total, err := h.repos.Articles.ListPublished(repository.ArticleFilter{
		SiteID: site.ID, Category: name, Page: repository.Page{Page: page, PageSize: pageSize},
	})
	if err != nil {
		h.serverError(c, err)
		return
	}
	if total == 0 {
		h.NotFound(c)
		return
	}
	p := h.newPage(c, site)
	p.CurrentCategory = name
	p.H1 = name
	p.Title = name + " - " + site.Name + pageSuffix(site.Language, page)
	p.Description = fmt.Sprintf("%s - %s", name, site.TDKDescription)
	p.Articles = h.views(p.BaseURL, list)
	h.sidebar(site, p)
	h.paginate(p, categoryURL(name), page, total)
	p.Breadcrumbs = []Crumb{{translate(site.Language, "home"), "/"}, {name, categoryURL(name)}}
	p.JSONLD = []template.JS{h.breadcrumbLD(p)}
	h.render(c, site, "category", p, http.StatusOK)
}

func (h *Handler) Tag(c *gin.Context) {
	site := middleware.GetSite(c)
	name := c.Param("name")
	if h.serveCached(c, site) {
		return
	}
	page := pageParam(c)
	list, total, err := h.repos.Articles.ListPublished(repository.ArticleFilter{
		SiteID: site.ID, Tag: name, Page: repository.Page{Page: page, PageSize: pageSize},
	})
	if err != nil {
		h.serverError(c, err)
		return
	}
	if total == 0 {
		h.NotFound(c)
		return
	}
	p := h.newPage(c, site)
	p.CurrentTag = name
	p.H1 = "#" + name
	p.Title = name + " - " + site.Name + pageSuffix(site.Language, page)
	p.Description = fmt.Sprintf("%s - %s", name, site.TDKDescription)
	p.Articles = h.views(p.BaseURL, list)
	h.sidebar(site, p)
	h.paginate(p, tagURL(name), page, total)
	// Thin tag archives: keep them crawlable but don't index them.
	p.Robots = "noindex,follow"
	p.Breadcrumbs = []Crumb{{translate(site.Language, "home"), "/"}, {"#" + name, tagURL(name)}}
	p.JSONLD = []template.JS{h.breadcrumbLD(p)}
	h.render(c, site, "tag", p, http.StatusOK)
}

func (h *Handler) Topic(c *gin.Context) {
	site := middleware.GetSite(c)
	slug := c.Param("slug")
	topic, err := h.repos.Topics.GetBySlug(site.ID, slug)
	if err != nil {
		h.NotFound(c)
		return
	}
	list, err := h.repos.Articles.ListPublishedByCategory(site.ID, topic.ClusterGroup, 100)
	if err != nil {
		h.serverError(c, err)
		return
	}
	p := h.newPage(c, site)
	p.H1 = topic.Title
	p.Title = topic.Title + " | " + site.Name
	p.Description = topic.MetaDescription
	if p.Description == "" {
		p.Description = topic.Intro
	}
	p.Canonical = p.BaseURL + model.TopicPath(topic.Slug)
	p.OGImage = topic.CoverImageURL
	p.Articles = h.views(p.BaseURL, list)
	p.Total = int64(len(list))
	p.Breadcrumbs = []Crumb{{translate(site.Language, "home"), "/"}, {topic.Title, model.TopicPath(topic.Slug)}}
	h.sidebar(site, p)
	h.render(c, site, "topic", p, http.StatusOK)
}

func (h *Handler) Article(c *gin.Context) {
	site := middleware.GetSite(c)
	// Ad landings (?fbclid=, ?utm_source=, ...) get CTA links carrying those
	// parameters, so they are rendered fresh instead of from the shared cache.
	if (site.CTAURL == "" || attributionParams(c.Request.URL.Query()) == nil) && h.serveCached(c, site) {
		return
	}
	art, err := h.repos.Articles.GetPublishedBySlug(site.ID, c.Param("slug"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		h.NotFound(c)
		return
	} else if err != nil {
		h.serverError(c, err)
		return
	}
	h.render(c, site, "article", h.articlePage(c, site, art), http.StatusOK)
}

// articlePage builds the article view model (shared by the public page and the admin preview).
func (h *Handler) articlePage(c *gin.Context, site *model.Site, art *model.Article) *PageData {
	p := h.newPage(c, site)
	v := h.toView(p.BaseURL, *art, true)
	if v.PublishedAt.IsZero() {
		v.PublishedAt = art.UpdatedAt // drafts in preview
	}
	v.ReadMinutes = readMinutes(art.ContentHTML, site.Language)
	visitor := attributionParams(c.Request.URL.Query())
	p.personalized = visitor != nil && site.CTAURL != ""
	p.CTAMid, p.CTAEnd = h.ctaBlocks(site, &v, site.Language, visitor)
	p.Article = &v
	p.Title = art.Title + " | " + site.Name
	p.Description = art.MetaDescription
	p.Keywords = art.Tags
	p.OGType = "article"
	p.OGImage = art.CoverImageURL
	p.Canonical = p.BaseURL + v.URL
	p.H1 = art.Title
	h.sidebar(site, p)

	if related, err := h.repos.Articles.Related(site.ID, art.ID, art.Category, 6); err == nil {
		p.Related = h.views(p.BaseURL, related)
	}

	p.Breadcrumbs = []Crumb{{translate(site.Language, "home"), "/"}}
	if art.Category != "" {
		crumbURL := categoryURL(art.Category)
		crumbName := art.Category
		if v.TopicURL != "" {
			crumbURL = v.TopicURL
			if v.TopicTitle != "" {
				crumbName = v.TopicTitle
			}
		}
		p.Breadcrumbs = append(p.Breadcrumbs, Crumb{crumbName, crumbURL})
	}
	p.Breadcrumbs = append(p.Breadcrumbs, Crumb{art.Title, v.URL})

	p.JSONLD = []template.JS{h.articleLD(p, art), h.breadcrumbLD(p)}
	if len(art.FAQJSON) > 0 {
		p.JSONLD = append(p.JSONLD, h.faqLD(art))
	}
	if ld := h.dramaLD(p, art); ld != "" {
		p.JSONLD = append(p.JSONLD, ld)
	}
	return p
}

func (h *Handler) NotFound(c *gin.Context) {
	path := c.Request.URL.Path
	if middleware.IsSystemPath(path) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	site := middleware.GetSite(c)
	if site == nil {
		c.String(http.StatusNotFound, "not found")
		return
	}
	// IndexNow ownership proof: https://domain/<key>.txt
	if site.IndexNowKey != "" && path == "/"+site.IndexNowKey+".txt" {
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(site.IndexNowKey))
		return
	}
	p := h.newPage(c, site)
	p.Title = translate(site.Language, "not_found") + " - " + site.Name
	p.Robots = "noindex,follow"
	p.Canonical = p.BaseURL + path
	h.sidebar(site, p)
	h.render(c, site, "notfound", p, http.StatusNotFound)
}

func (h *Handler) serverError(c *gin.Context, err error) {
	log.Printf("[seo] %s %s: %v", c.Request.Host, c.Request.URL.Path, err)
	c.String(http.StatusInternalServerError, "internal error")
}

// ---------- JSON-LD ----------

func (h *Handler) articleLD(p *PageData, a *model.Article) template.JS {
	published := a.CreatedAt
	if a.PublishedAt != nil {
		published = *a.PublishedAt
	}
	org := map[string]any{"@type": "Organization", "name": p.Site.Name, "url": p.BaseURL}
	ld := map[string]any{
		"@context":         "https://schema.org",
		"@type":            "Article",
		"headline":         a.Title,
		"description":      a.MetaDescription,
		"datePublished":    published.Format(time.RFC3339),
		"dateModified":     a.UpdatedAt.Format(time.RFC3339),
		"author":           org,
		"publisher":        org,
		"inLanguage":       p.Site.Language,
		"mainEntityOfPage": map[string]any{"@type": "WebPage", "@id": p.Canonical},
	}
	if a.CoverImageURL != "" {
		ld["image"] = []string{a.CoverImageURL}
	}
	if a.Tags != "" {
		ld["keywords"] = a.Tags
	}
	if id := dramaEntityID(p, a); id != "" {
		ld["about"] = map[string]any{"@id": id}
		if a.Drama.Summary != "" {
			ld["abstract"] = a.Drama.Summary
		}
	}
	return marshalLD(ld)
}

// dramaEntityID is the @id of the TVSeries / ItemList entity described by a
// short-drama article ("" when the article carries no drama facts).
func dramaEntityID(p *PageData, a *model.Article) string {
	if a.Drama == nil {
		return ""
	}
	switch {
	case a.Drama.Kind == model.DramaKindSeries && a.Drama.Title != "":
		return p.Canonical + "#series"
	case a.Drama.Kind == model.DramaKindList && len(a.Drama.Items) > 0:
		return p.Canonical + "#list"
	}
	return ""
}

// dramaLD emits the structured drama summary: a TVSeries for single-title
// articles, an ItemList of TVSeries for rankings / roundups.
func (h *Handler) dramaLD(p *PageData, a *model.Article) template.JS {
	id := dramaEntityID(p, a)
	if id == "" {
		return ""
	}
	d := a.Drama
	if d.Kind == model.DramaKindList {
		items := make([]map[string]any, 0, len(d.Items))
		for i, it := range d.Items {
			series := map[string]any{"@type": "TVSeries", "name": it.Title}
			if it.Genre != "" {
				series["genre"] = it.Genre
			}
			items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "item": series})
		}
		ld := map[string]any{
			"@context":        "https://schema.org",
			"@type":           "ItemList",
			"@id":             id,
			"name":            a.Title,
			"itemListOrder":   "https://schema.org/ItemListOrderAscending",
			"numberOfItems":   len(items),
			"itemListElement": items,
		}
		if d.Summary != "" {
			ld["description"] = d.Summary
		}
		return marshalLD(ld)
	}
	ld := map[string]any{
		"@context":   "https://schema.org",
		"@type":      "TVSeries",
		"@id":        id,
		"name":       d.Title,
		"inLanguage": p.Site.Language,
		"subjectOf":  map[string]any{"@type": "Article", "headline": a.Title, "url": p.Canonical},
	}
	if d.AlternateName != "" {
		ld["alternateName"] = d.AlternateName
	}
	if len(d.Genres) > 0 {
		ld["genre"] = d.Genres
	}
	if d.Episodes > 0 {
		ld["numberOfEpisodes"] = d.Episodes
	}
	if len(d.Cast) > 0 {
		actors := make([]map[string]any, 0, len(d.Cast))
		for _, name := range d.Cast {
			actors = append(actors, map[string]any{"@type": "Person", "name": name})
		}
		ld["actor"] = actors
	}
	if len(d.Tropes) > 0 {
		ld["keywords"] = strings.Join(d.Tropes, ", ")
	}
	if d.Summary != "" {
		ld["description"] = d.Summary
	}
	if a.CoverImageURL != "" {
		ld["image"] = a.CoverImageURL
	}
	return marshalLD(ld)
}

func (h *Handler) faqLD(a *model.Article) template.JS {
	items := make([]map[string]any, 0, len(a.FAQJSON))
	for _, f := range a.FAQJSON {
		items = append(items, map[string]any{
			"@type":          "Question",
			"name":           f.Question,
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": f.Answer},
		})
	}
	return marshalLD(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "FAQPage",
		"mainEntity": items,
	})
}

func (h *Handler) breadcrumbLD(p *PageData) template.JS {
	items := make([]map[string]any, 0, len(p.Breadcrumbs))
	for i, b := range p.Breadcrumbs {
		items = append(items, map[string]any{
			"@type": "ListItem", "position": i + 1, "name": b.Name, "item": p.BaseURL + b.URL,
		})
	}
	return marshalLD(map[string]any{
		"@context":        "https://schema.org",
		"@type":           "BreadcrumbList",
		"itemListElement": items,
	})
}

// ---------- sitemap & robots ----------

type urlEntry struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	Xmlns   string     `xml:"xmlns,attr"`
	URLs    []urlEntry `xml:"url"`
}

type sitemapRef struct {
	Loc string `xml:"loc"`
}

type sitemapIndex struct {
	XMLName  xml.Name     `xml:"sitemapindex"`
	Xmlns    string       `xml:"xmlns,attr"`
	Sitemaps []sitemapRef `xml:"sitemap"`
}

// Sitemap serves /sitemap.xml. Sites within the 50k URL limit get a single
// urlset; larger sites get a sitemapindex pointing at /sitemap-N.xml pages.
func (h *Handler) Sitemap(c *gin.Context) {
	site := middleware.GetSite(c)
	key := cache.SitePrefix(site.ID) + "sitemap"
	if v, ok := h.cache.Get(key); ok {
		c.Header("X-Cache", "HIT")
		c.Data(http.StatusOK, "application/xml; charset=utf-8", v.([]byte))
		return
	}

	base := h.baseURL(c, site)
	cats, _ := h.repos.Articles.Categories(site.ID)
	topics, _ := h.repos.Topics.List(site.ID)
	staticCount := 1 + len(cats) + len(topics) // home + categories + topics
	articleCount, err := h.repos.Articles.CountPublished(site.ID)
	if err != nil {
		h.serverError(c, err)
		return
	}
	total := int64(staticCount) + articleCount

	var body []byte
	if total <= int64(maxSitemap) {
		body, err = h.buildURLSet(site.ID, base, cats, topics, 0, maxSitemap-staticCount, true)
	} else {
		body, err = h.buildSitemapIndex(base, staticCount, int(articleCount))
	}
	if err != nil {
		h.serverError(c, err)
		return
	}
	h.cache.Set(key, body, sitemapTTL)
	c.Data(http.StatusOK, "application/xml; charset=utf-8", body)
}

// SitemapPage serves /sitemap-:n.xml for paginated urlsets (1-based).
func (h *Handler) SitemapPage(c *gin.Context) {
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil || n < 1 {
		c.Status(http.StatusNotFound)
		return
	}
	site := middleware.GetSite(c)
	key := cache.SitePrefix(site.ID) + "sitemap:" + strconv.Itoa(n)
	if v, ok := h.cache.Get(key); ok {
		c.Header("X-Cache", "HIT")
		c.Data(http.StatusOK, "application/xml; charset=utf-8", v.([]byte))
		return
	}

	base := h.baseURL(c, site)
	cats, _ := h.repos.Articles.Categories(site.ID)
	topics, _ := h.repos.Topics.List(site.ID)
	staticCount := 1 + len(cats) + len(topics)
	articleCount, err := h.repos.Articles.CountPublished(site.ID)
	if err != nil {
		h.serverError(c, err)
		return
	}
	pages := sitemapPageCount(staticCount, int(articleCount))
	if n > pages {
		c.Status(http.StatusNotFound)
		return
	}

	var (
		offset     int
		limit      int
		withStatic bool
	)
	if n == 1 {
		withStatic = true
		limit = maxSitemap - staticCount
		offset = 0
	} else {
		firstArticleCap := maxSitemap - staticCount
		if firstArticleCap < 0 {
			firstArticleCap = 0
		}
		offset = firstArticleCap + (n-2)*maxSitemap
		limit = maxSitemap
	}
	body, err := h.buildURLSet(site.ID, base, cats, topics, offset, limit, withStatic)
	if err != nil {
		h.serverError(c, err)
		return
	}
	h.cache.Set(key, body, sitemapTTL)
	c.Data(http.StatusOK, "application/xml; charset=utf-8", body)
}

func sitemapPageCount(staticCount, articleCount int) int {
	if articleCount < 0 {
		articleCount = 0
	}
	firstCap := maxSitemap - staticCount
	if firstCap < 0 {
		firstCap = 0
	}
	if articleCount <= firstCap {
		return 1
	}
	rest := articleCount - firstCap
	return 1 + (rest+maxSitemap-1)/maxSitemap
}

func (h *Handler) buildSitemapIndex(base string, staticCount, articleCount int) ([]byte, error) {
	pages := sitemapPageCount(staticCount, articleCount)
	idx := sitemapIndex{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for i := 1; i <= pages; i++ {
		idx.Sitemaps = append(idx.Sitemaps, sitemapRef{Loc: fmt.Sprintf("%s/sitemap-%d.xml", base, i)})
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(idx); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (h *Handler) buildURLSet(siteID uint, base string, cats []repository.NameCount, topics []model.Topic, articleOffset, articleLimit int, withStatic bool) ([]byte, error) {
	set := urlSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	if withStatic {
		set.URLs = append(set.URLs, urlEntry{Loc: base + "/"})
		for _, cat := range cats {
			set.URLs = append(set.URLs, urlEntry{Loc: base + categoryURL(cat.Name)})
		}
		for _, t := range topics {
			set.URLs = append(set.URLs, urlEntry{Loc: base + model.TopicPath(t.Slug), LastMod: t.UpdatedAt.Format(time.RFC3339)})
		}
	}
	if articleLimit > 0 {
		entries, err := h.repos.Articles.SitemapEntries(siteID, articleLimit, articleOffset)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			last := e.UpdatedAt
			if last.IsZero() && e.PublishedAt != nil {
				last = *e.PublishedAt
			}
			set.URLs = append(set.URLs, urlEntry{
				Loc:     base + model.ArticlePath(e.Slug),
				LastMod: last.Format(time.RFC3339),
			})
		}
		if withStatic && len(set.URLs) > 0 && len(entries) > 0 {
			// Home page freshness = newest article on this page.
			set.URLs[0].LastMod = set.URLs[len(set.URLs)-len(entries)].LastMod
		}
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(set); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Robots outputs a robots.txt that points at this host's sitemap.
func (h *Handler) Robots(c *gin.Context) {
	site := middleware.GetSite(c)
	base := h.baseURL(c, site)
	var b strings.Builder
	b.WriteString("User-agent: *\nAllow: /\nDisallow: /api/\nDisallow: /admin/\n\n")
	b.WriteString("# LLM-friendly site index: " + base + "/llms.txt\n")
	b.WriteString("Sitemap: " + base + "/sitemap.xml\n")
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(b.String()))
}
