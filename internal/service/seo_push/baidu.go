package seo_push

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// BaiduResponse is the JSON body returned by data.zz.baidu.com/urls.
type BaiduResponse struct {
	Remain      int `json:"remain"`
	Success     int `json:"success"`
	NotSameSite int `json:"not_same_site"`
	NotValid    int `json:"not_valid"`
}

// ParseBaiduResponse extracts remain/success from a Baidu push response body.
// ok is false when the body is not recognisable Baidu JSON.
func ParseBaiduResponse(body string) (resp BaiduResponse, ok bool) {
	body = strings.TrimSpace(body)
	if body == "" || !strings.Contains(body, `"success"`) {
		return BaiduResponse{}, false
	}
	// Body may be prefixed with "HTTP 200 " in logged form; strip a leading status.
	if i := strings.Index(body, "{"); i >= 0 {
		body = body[i:]
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		return BaiduResponse{}, false
	}
	return resp, true
}

func (p *Pusher) baiduQuotaKey(siteID uint) string {
	return fmt.Sprintf("%d", siteID)
}

func (p *Pusher) baiduPaused(siteID uint) (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.baiduQuota == nil {
		return false, ""
	}
	q, ok := p.baiduQuota[p.baiduQuotaKey(siteID)]
	if !ok {
		return false, ""
	}
	today := time.Now().Format("2006-01-02")
	if q.day != today {
		return false, ""
	}
	if q.exhausted || q.remain <= 0 {
		return true, fmt.Sprintf("baidu daily quota exhausted (remain=%d); paused until tomorrow", q.remain)
	}
	return false, ""
}

func (p *Pusher) recordBaiduQuota(siteID uint, remain int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.baiduQuota == nil {
		p.baiduQuota = map[string]baiduDayQuota{}
	}
	today := time.Now().Format("2006-01-02")
	p.baiduQuota[p.baiduQuotaKey(siteID)] = baiduDayQuota{
		day:       today,
		remain:    remain,
		exhausted: remain <= 0,
	}
}

// BaiduRemain returns the cached remain quota for a site today (-1 if unknown).
func (p *Pusher) BaiduRemain(siteID uint) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.baiduQuota == nil {
		return -1
	}
	q, ok := p.baiduQuota[p.baiduQuotaKey(siteID)]
	if !ok || q.day != time.Now().Format("2006-01-02") {
		return -1
	}
	return q.remain
}

func applyBaiduResult(res *Result, status int, text string, siteID uint, p *Pusher) {
	parsed, ok := ParseBaiduResponse(text)
	res.Success = status == http.StatusOK && ok && parsed.Success > 0
	if ok {
		p.recordBaiduQuota(siteID, parsed.Remain)
		res.Response = fmt.Sprintf("HTTP %d success=%d remain=%d %s", status, parsed.Success, parsed.Remain, text)
		if parsed.Remain <= 0 {
			res.Response += " (quota exhausted; further pushes paused today)"
		}
		return
	}
	res.Success = status == http.StatusOK && strings.Contains(text, `"success"`)
	res.Response = fmt.Sprintf("HTTP %d %s", status, text)
}
