package seo

import (
	"bytes"
	"encoding/xml"
	"html"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/model"
)

const feedItems = 50

// ---------- RSS 2.0 ----------

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Media   string     `xml:"xmlns:media,attr"`
	Content string     `xml:"xmlns:content,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate,omitempty"`
	Generator     string    `xml:"generator"`
	Self          xmlLink   `xml:"atom:link"`
	Items         []rssItem `xml:"item"`
}

type xmlLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type mediaContent struct {
	URL    string `xml:"url,attr"`
	Medium string `xml:"medium,attr"`
	Type   string `xml:"type,attr,omitempty"`
}

type cdata struct {
	Value string `xml:",cdata"`
}

type rssItem struct {
	Title       string        `xml:"title"`
	Link        string        `xml:"link"`
	GUID        rssGUID       `xml:"guid"`
	PubDate     string        `xml:"pubDate,omitempty"`
	Description string        `xml:"description"`
	Categories  []string      `xml:"category"`
	Enclosure   *rssEnclosure `xml:"enclosure,omitempty"`
	Media       *mediaContent `xml:"media:content,omitempty"`
	Content     *cdata        `xml:"content:encoded,omitempty"`
}

// ---------- Atom 1.0 ----------

type atomFeed struct {
	XMLName  xml.Name    `xml:"feed"`
	Xmlns    string      `xml:"xmlns,attr"`
	Media    string      `xml:"xmlns:media,attr"`
	Title    string      `xml:"title"`
	Subtitle string      `xml:"subtitle,omitempty"`
	ID       string      `xml:"id"`
	Updated  string      `xml:"updated"`
	Links    []xmlLink   `xml:"link"`
	Author   atomAuthor  `xml:"author"`
	Entries  []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
	URI  string `xml:"uri,omitempty"`
}

type atomText struct {
	Type  string `xml:"type,attr,omitempty"`
	Value string `xml:",chardata"`
}

type atomCategory struct {
	Term string `xml:"term,attr"`
}

type atomEntry struct {
	Title      string         `xml:"title"`
	ID         string         `xml:"id"`
	Links      []xmlLink      `xml:"link"`
	Published  string         `xml:"published,omitempty"`
	Updated    string         `xml:"updated"`
	Summary    atomText       `xml:"summary"`
	Categories []atomCategory `xml:"category"`
	Media      *mediaContent  `xml:"media:content,omitempty"`
	Content    *atomText      `xml:"content,omitempty"`
}

// feedEntry is the shared projection of one article for both formats.
type feedEntry struct {
	Title, URL, Summary, Image, ImageType string
	Categories                            []string
	Published, Updated                    time.Time
}

func (h *Handler) feedEntries(site *model.Site, base string) ([]feedEntry, time.Time, error) {
	list, err := h.repos.Articles.LatestPublished(site.ID, feedItems, false)
	if err != nil {
		return nil, time.Time{}, err
	}
	var newest time.Time
	out := make([]feedEntry, 0, len(list))
	for _, a := range list {
		e := feedEntry{Title: a.Title, URL: base + model.ArticlePath(a.Slug), Summary: oneLineSummary(a), Updated: a.UpdatedAt}
		if a.PublishedAt != nil {
			e.Published = *a.PublishedAt
		}
		if e.Updated.Before(e.Published) {
			e.Updated = e.Published
		}
		if e.Updated.After(newest) {
			newest = e.Updated
		}
		if a.CoverImageURL != "" {
			e.Image = absoluteURL(base, a.CoverImageURL)
			e.ImageType = imageMime(e.Image)
		}
		if a.Category != "" {
			e.Categories = append(e.Categories, a.Category)
		}
		for _, t := range strings.Split(a.Tags, ",") {
			if t = strings.TrimSpace(t); t != "" {
				e.Categories = append(e.Categories, t)
			}
		}
		out = append(out, e)
	}
	if newest.IsZero() {
		newest = time.Now()
	}
	return out, newest, nil
}

// entryHTML is the rich body used by readers / sync tools (cover + summary + link).
func entryHTML(e feedEntry, readMore string) string {
	var b strings.Builder
	if e.Image != "" {
		b.WriteString(`<p><img src="` + html.EscapeString(e.Image) + `" alt="` + html.EscapeString(e.Title) + `"></p>`)
	}
	b.WriteString("<p>" + html.EscapeString(e.Summary) + "</p>")
	b.WriteString(`<p><a href="` + html.EscapeString(e.URL) + `">` + html.EscapeString(readMore) + "</a></p>")
	return b.String()
}

func imageMime(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	switch strings.ToLower(path.Ext(u)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".avif":
		return "image/avif"
	default:
		return "image/jpeg"
	}
}

func encodeXML(v any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func feedDescription(site *model.Site) string {
	if d := strings.TrimSpace(site.TDKDescription); d != "" {
		return d
	}
	return siteTitle(site)
}

// RSS serves /rss.xml: the latest published articles (RSS 2.0 + media/content extensions).
func (h *Handler) RSS(c *gin.Context) {
	h.serveGenerated(c, "rss", "application/rss+xml; charset=utf-8", func(site *model.Site, base string) ([]byte, error) {
		entries, newest, err := h.feedEntries(site, base)
		if err != nil {
			return nil, err
		}
		feed := rssFeed{
			Version: "2.0",
			Atom:    "http://www.w3.org/2005/Atom",
			Media:   "http://search.yahoo.com/mrss/",
			Content: "http://purl.org/rss/1.0/modules/content/",
			Channel: rssChannel{
				Title: siteTitle(site), Link: base + "/", Description: feedDescription(site), Language: site.Language,
				LastBuildDate: newest.Format(time.RFC1123Z), Generator: "ai-seo-system",
				Self: xmlLink{Href: base + "/rss.xml", Rel: "self", Type: "application/rss+xml"},
			},
		}
		readMore := translate(site.Language, "read_more")
		for _, e := range entries {
			item := rssItem{
				Title: e.Title, Link: e.URL, GUID: rssGUID{IsPermaLink: "true", Value: e.URL},
				Description: e.Summary, Categories: e.Categories, Content: &cdata{entryHTML(e, readMore)},
			}
			if !e.Published.IsZero() {
				item.PubDate = e.Published.Format(time.RFC1123Z)
			}
			if e.Image != "" {
				item.Enclosure = &rssEnclosure{URL: e.Image, Length: "0", Type: e.ImageType}
				item.Media = &mediaContent{URL: e.Image, Medium: "image", Type: e.ImageType}
			}
			feed.Channel.Items = append(feed.Channel.Items, item)
		}
		return encodeXML(feed)
	})
}

// Atom serves /atom.xml with the same entries as /rss.xml.
func (h *Handler) Atom(c *gin.Context) {
	h.serveGenerated(c, "atom", "application/atom+xml; charset=utf-8", func(site *model.Site, base string) ([]byte, error) {
		entries, newest, err := h.feedEntries(site, base)
		if err != nil {
			return nil, err
		}
		feed := atomFeed{
			Xmlns: "http://www.w3.org/2005/Atom", Media: "http://search.yahoo.com/mrss/",
			Title: siteTitle(site), Subtitle: feedDescription(site), ID: base + "/", Updated: newest.Format(time.RFC3339),
			Links: []xmlLink{
				{Href: base + "/atom.xml", Rel: "self", Type: "application/atom+xml"},
				{Href: base + "/", Rel: "alternate", Type: "text/html"},
			},
			Author: atomAuthor{Name: site.Name, URI: base + "/"},
		}
		readMore := translate(site.Language, "read_more")
		for _, e := range entries {
			entry := atomEntry{
				Title: e.Title, ID: e.URL, Updated: e.Updated.Format(time.RFC3339),
				Links:   []xmlLink{{Href: e.URL, Rel: "alternate", Type: "text/html"}},
				Summary: atomText{Type: "text", Value: e.Summary},
				Content: &atomText{Type: "html", Value: entryHTML(e, readMore)},
			}
			if !e.Published.IsZero() {
				entry.Published = e.Published.Format(time.RFC3339)
			}
			for _, cat := range e.Categories {
				entry.Categories = append(entry.Categories, atomCategory{Term: cat})
			}
			if e.Image != "" {
				entry.Links = append(entry.Links, xmlLink{Href: e.Image, Rel: "enclosure", Type: e.ImageType})
				entry.Media = &mediaContent{URL: e.Image, Medium: "image", Type: e.ImageType}
			}
			feed.Entries = append(feed.Entries, entry)
		}
		return encodeXML(feed)
	})
}
