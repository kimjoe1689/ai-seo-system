package seo

import "testing"

func TestSitemapPageCount(t *testing.T) {
	cases := []struct {
		static, articles, want int
	}{
		{1, 0, 1},
		{10, maxSitemap - 10, 1},
		{10, maxSitemap - 9, 2},
		{1, maxSitemap, 2},
		{1, maxSitemap + maxSitemap, 3},
		{maxSitemap, 1, 2}, // first page has no article slots
	}
	for _, c := range cases {
		if got := sitemapPageCount(c.static, c.articles); got != c.want {
			t.Errorf("sitemapPageCount(%d,%d) = %d, want %d", c.static, c.articles, got, c.want)
		}
	}
}
