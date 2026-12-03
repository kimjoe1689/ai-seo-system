package blueprint

import (
	"fmt"
	"strings"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/imagegen"
)

// Spec is a one-click site bootstrap pack.
type Spec struct {
	ID                string `json:"id"`
	Label             string `json:"label"`
	Description       string `json:"description"`
	ThemeName         string `json:"theme_name"`
	PromptProfile     string `json:"prompt_profile"`
	TargetMarket      string `json:"target_market"`
	Language          string `json:"language"`
	DailyPublishCount int    `json:"daily_publish_count"`
	ImageStyle        string `json:"image_style"`
	PushIndexNow      bool   `json:"push_indexnow"`
	PushBaidu         bool   `json:"push_baidu"`
	AutoSocial        bool   `json:"auto_social"`
	AutoGenerate      bool   `json:"auto_generate"`
}

var catalog = []Spec{
	{
		ID: "cn-video-hub", Label: "国内影视/短视频聚合站",
		Description: "portal-grid + 资讯入口向内容，日更 25，百度/必应推送",
		ThemeName:   "portal-grid", PromptProfile: "default", TargetMarket: model.MarketCN, Language: "zh-CN",
		DailyPublishCount: 25, ImageStyle: imagegen.StyleNeon, PushIndexNow: true, PushBaidu: true, AutoGenerate: true,
	},
	{
		ID: "cn-comic-hub", Label: "国内漫画/二次元专题站",
		Description: "wiki-guide + 漫画指南向内容，日更 20，网点封面风格",
		ThemeName:   "wiki-guide", PromptProfile: "default", TargetMarket: model.MarketCN, Language: "zh-CN",
		DailyPublishCount: 20, ImageStyle: imagegen.StyleComic, PushIndexNow: true, PushBaidu: true, AutoGenerate: true,
	},
	{
		ID: "cn-drama-fast", Label: "国内短剧/漫剧快讯站",
		Description: "editorial-minimal + cn_drama_guide，日更 30",
		ThemeName:   "editorial-minimal", PromptProfile: "cn_drama_guide", TargetMarket: model.MarketCN, Language: "zh-CN",
		DailyPublishCount: 30, ImageStyle: imagegen.StyleMinimal, PushIndexNow: true, PushBaidu: true, AutoGenerate: true,
	},
	{
		ID: "global-drama-pro", Label: "海外短剧增长站",
		Description: "cinema-dark + global_drama_watch，IndexNow + 社媒包",
		ThemeName:   "cinema-dark", PromptProfile: "global_drama_watch", TargetMarket: model.MarketGlobal, Language: "en",
		DailyPublishCount: 20, ImageStyle: imagegen.StyleDarkStream, PushIndexNow: true, AutoSocial: true, AutoGenerate: true,
	},
}

// List returns built-in blueprints.
func List() []Spec { return append([]Spec(nil), catalog...) }

// Get returns a blueprint by id.
func Get(id string) (Spec, error) {
	id = strings.TrimSpace(id)
	for _, s := range catalog {
		if s.ID == id {
			return s, nil
		}
	}
	return Spec{}, fmt.Errorf("unknown blueprint %q", id)
}

// ApplyToSite fills site fields from a blueprint without overwriting domain/name/CTA.
func ApplyToSite(s *model.Site, bp Spec) {
	s.ThemeName = bp.ThemeName
	s.PromptProfile = bp.PromptProfile
	s.TargetMarket = bp.TargetMarket
	s.Language = bp.Language
	s.DailyPublishCount = bp.DailyPublishCount
	s.ImageStyle = bp.ImageStyle
	s.PushIndexNow = bp.PushIndexNow
	s.PushBaidu = bp.PushBaidu
	s.AutoSocial = bp.AutoSocial
	s.AutoGenerate = bp.AutoGenerate
	s.Status = model.SiteActive
	if s.TDKTitle == "" {
		s.TDKTitle = s.Name
	}
}
