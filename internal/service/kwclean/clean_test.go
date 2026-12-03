package kwclean

import (
	"testing"
)

func TestClusterRoot(t *testing.T) {
	cases := map[string]string{
		"某某短剧官网":       "某某短剧",
		"Foo Drama 下载": "Foo Drama",
		"Bar online":   "Bar",
	}
	for in, want := range cases {
		if got := ClusterRoot(in); !stringsEqualFoldHasPrefix(got, want) && got != want {
			// Allow exact match
			if got != want {
				t.Errorf("ClusterRoot(%q)=%q want %q", in, got, want)
			}
		}
	}
}

func stringsEqualFoldHasPrefix(got, want string) bool {
	return got == want
}

func TestBlockedAndNormalize(t *testing.T) {
	if NormalizeKeyword("  a   b  ") != "a b" {
		t.Fatal(NormalizeKeyword("  a   b  "))
	}
	bl := ParseBlacklist("赌博\n色情")
	if !Blocked("最新赌博平台", bl) {
		t.Fatal("expected blocked")
	}
	if Blocked("正常短剧", bl) {
		t.Fatal("false positive")
	}
}

func TestEnrich(t *testing.T) {
	c, v := Enrich("热门漫画在线版", "", "", true)
	if c == "" || v != "comic" {
		t.Fatalf("cluster=%q vertical=%q", c, v)
	}
}
