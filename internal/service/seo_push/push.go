// Package seo_push notifies search engines about new / updated URLs:
// IndexNow (Bing, Yandex, Seznam, Naver), Google Indexing API and Baidu.
package seo_push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/woo/ai-seo-system/internal/model"
)

// Setting key holding the Google service-account JSON (global for all sites).
const KeyGoogleServiceAccount = "push.google_service_account"

const (
	EngineIndexNow = "indexnow"
	EngineGoogle   = "google"
	EngineBaidu    = "baidu"
)

type Result struct {
	Engine   string
	URL      string // URL(s) pushed ("a, b" for batch engines)
	Success  bool
	Response string
}

type baiduDayQuota struct {
	day       string // YYYY-MM-DD
	remain    int
	exhausted bool
}

type Pusher struct {
	http *http.Client

	// Overridable endpoints (tests).
	IndexNowEndpoint string
	GoogleEndpoint   string
	BaiduEndpoint    string

	mu         sync.Mutex
	tokens     map[string]cachedToken
	baiduQuota map[string]baiduDayQuota // keyed by site id
}

type cachedToken struct {
	token   string
	expires time.Time
}

func New() *Pusher {
	return &Pusher{
		http:             &http.Client{Timeout: 20 * time.Second},
		IndexNowEndpoint: "https://api.indexnow.org/indexnow",
		GoogleEndpoint:   "https://indexing.googleapis.com/v3/urlNotifications:publish",
		BaiduEndpoint:    "http://data.zz.baidu.com/urls",
		tokens:           map[string]cachedToken{},
	}
}

// PushAll pushes the URLs to every engine enabled on the site. Failures of one
// engine never block the others; every outcome is returned for logging.
func (p *Pusher) PushAll(ctx context.Context, site *model.Site, urls []string, googleServiceAccountJSON string) []Result {
	if len(urls) == 0 {
		return nil
	}
	var results []Result
	if site.PushIndexNow && site.IndexNowKey != "" {
		results = append(results, p.IndexNow(ctx, site, urls))
	}
	if site.PushGoogle {
		results = append(results, p.Google(ctx, googleServiceAccountJSON, urls)...)
	}
	if site.PushBaidu && site.BaiduToken != "" {
		results = append(results, p.Baidu(ctx, site, urls))
	}
	return results
}

// ---------- IndexNow ----------

func (p *Pusher) IndexNow(ctx context.Context, site *model.Site, urls []string) Result {
	res := Result{Engine: EngineIndexNow, URL: strings.Join(urls, ", ")}
	scheme := "https"
	if u, err := url.Parse(urls[0]); err == nil && u.Scheme != "" {
		scheme = u.Scheme
	}
	payload := map[string]any{
		"host":        site.Domain,
		"key":         site.IndexNowKey,
		"keyLocation": fmt.Sprintf("%s://%s/%s.txt", scheme, site.Domain, site.IndexNowKey),
		"urlList":     urls,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.IndexNowEndpoint, bytes.NewReader(body))
	if err != nil {
		res.Response = err.Error()
		return res
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	status, text, err := p.send(req)
	if err != nil {
		res.Response = err.Error()
		return res
	}
	res.Success = status == http.StatusOK || status == http.StatusAccepted
	res.Response = fmt.Sprintf("HTTP %d %s", status, text)
	return res
}

// ---------- Baidu ----------

func (p *Pusher) Baidu(ctx context.Context, site *model.Site, urls []string) Result {
	res := Result{Engine: EngineBaidu, URL: strings.Join(urls, ", ")}
	if paused, msg := p.baiduPaused(site.ID); paused {
		res.Response = msg
		return res
	}
	endpoint := fmt.Sprintf("%s?site=%s&token=%s", p.BaiduEndpoint, url.QueryEscape(site.Domain), url.QueryEscape(site.BaiduToken))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(strings.Join(urls, "\n")))
	if err != nil {
		res.Response = err.Error()
		return res
	}
	req.Header.Set("Content-Type", "text/plain")
	status, text, err := p.send(req)
	if err != nil {
		res.Response = err.Error()
		return res
	}
	applyBaiduResult(&res, status, text, site.ID, p)
	return res
}

// ---------- Google Indexing API ----------

type serviceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

func (p *Pusher) Google(ctx context.Context, saJSON string, urls []string) []Result {
	fail := func(u, msg string) []Result {
		return []Result{{Engine: EngineGoogle, URL: u, Response: msg}}
	}
	if strings.TrimSpace(saJSON) == "" {
		return fail(strings.Join(urls, ", "), "Google service account JSON is not configured")
	}
	var sa serviceAccount
	if err := json.Unmarshal([]byte(saJSON), &sa); err != nil || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return fail(strings.Join(urls, ", "), "invalid Google service account JSON")
	}
	token, err := p.googleToken(ctx, sa)
	if err != nil {
		return fail(strings.Join(urls, ", "), "oauth: "+err.Error())
	}

	out := make([]Result, 0, len(urls))
	for _, u := range urls {
		res := Result{Engine: EngineGoogle, URL: u}
		body, _ := json.Marshal(map[string]string{"url": u, "type": "URL_UPDATED"})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.GoogleEndpoint, bytes.NewReader(body))
		if err != nil {
			res.Response = err.Error()
			out = append(out, res)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		status, text, err := p.send(req)
		if err != nil {
			res.Response = err.Error()
		} else {
			res.Success = status == http.StatusOK
			res.Response = fmt.Sprintf("HTTP %d %s", status, text)
		}
		out = append(out, res)
	}
	return out
}

func (p *Pusher) googleToken(ctx context.Context, sa serviceAccount) (string, error) {
	p.mu.Lock()
	if t, ok := p.tokens[sa.ClientEmail]; ok && time.Now().Before(t.expires) {
		p.mu.Unlock()
		return t.token, nil
	}
	p.mu.Unlock()

	tokenURI := sa.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/indexing",
		"aud":   tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}).SignedString(key)
	if err != nil {
		return "", err
	}

	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {assertion},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, text, err := p.send(req)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("token endpoint HTTP %d: %s", status, text)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(text), &tr); err != nil || tr.AccessToken == "" {
		return "", errors.New("token endpoint returned no access_token")
	}
	p.mu.Lock()
	p.tokens[sa.ClientEmail] = cachedToken{tr.AccessToken, now.Add(time.Duration(tr.ExpiresIn-60) * time.Second)}
	p.mu.Unlock()
	return tr.AccessToken, nil
}

func (p *Pusher) send(req *http.Request) (int, string, error) {
	resp, err := p.http.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return resp.StatusCode, strings.TrimSpace(string(b)), nil
}
