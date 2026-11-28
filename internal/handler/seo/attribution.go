package seo

import (
	"net/url"
	"strings"
	"unicode"
)

// attributionKeys are the visitor query parameters forwarded to the CTA target
// so ad clicks (Meta / TikTok / Google) stay attributable on the main site.
var attributionKeys = []string{"utm_source", "utm_medium", "utm_campaign", "fbclid", "ttclid", "gclid"}

const maxAttributionValue = 512

// attributionParams extracts the forwardable parameters from a request query.
// Oversized or control-character values are ignored.
func attributionParams(q url.Values) url.Values {
	var out url.Values
	for _, k := range attributionKeys {
		v := strings.TrimSpace(q.Get(k))
		if v == "" || len(v) > maxAttributionValue || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			continue
		}
		if out == nil {
			out = url.Values{}
		}
		out.Set(k, v)
	}
	return out
}

// ctaLink builds the CTA target URL:
//   - parameters written into the configured cta_url always win;
//   - otherwise the default SEO tagging is added (utm_source=<domain>,
//     utm_medium=seo, utm_campaign=cta, utm_content=<position>);
//   - the visitor's utm_source / utm_medium / utm_campaign and ad click IDs
//     replace the generated defaults, so paid traffic keeps its attribution
//     while utm_content still records which CTA was clicked.
func ctaLink(raw, domain, position string, visitor url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	configured := make(map[string]bool, len(q))
	for k := range q {
		configured[k] = true
	}
	if q.Get("utm_source") == "" {
		q.Set("utm_source", domain)
		q.Set("utm_medium", "seo")
		q.Set("utm_campaign", "cta")
		q.Set("utm_content", position)
	}
	for _, k := range attributionKeys {
		if v := visitor.Get(k); v != "" && !configured[k] {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
