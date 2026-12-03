package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/service/llm"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
	"github.com/woo/ai-seo-system/internal/service/seo_push"
)

type llmSettings struct {
	BaseURL     string  `json:"base_url"`
	APIKey      string  `json:"api_key,omitempty"` // write-only: empty or masked on PUT keeps the stored key
	ClearAPIKey bool    `json:"clear_api_key,omitempty"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"max_tokens"`
}

type settingsPayload struct {
	LLM  llmSettings `json:"llm"`
	Push struct {
		GoogleServiceAccountJSON  string `json:"google_service_account_json,omitempty"`
		ClearGoogleServiceAccount bool   `json:"clear_google_service_account,omitempty"`
	} `json:"push"`
	Content struct {
		CoverImageTemplate string `json:"cover_image_template"`
		KeywordBlacklist   string `json:"keyword_blacklist"`
	} `json:"content"`
	Image struct {
		BaseURL     string `json:"base_url"`
		APIKey      string `json:"api_key,omitempty"`
		ClearAPIKey bool   `json:"clear_api_key,omitempty"`
		Model       string `json:"model"`
	} `json:"image"`
}

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "****"
	}
	return "****" + k[len(k)-4:]
}

// isMaskedSecret reports whether input looks like a previously returned mask
// for the stored secret, so accidental round-trips never overwrite the real key.
func isMaskedSecret(input, stored string) bool {
	if input == "" || stored == "" {
		return false
	}
	if input == maskKey(stored) {
		return true
	}
	return len(stored) > 8 && input == stored[:3]+"****"+stored[len(stored)-4:]
}

func (h *Handler) GetSettings(c *gin.Context) {
	cfg := llm.ConfigFromSettings(h.repos.Settings.Get)
	googleJSON := h.repos.Settings.GetOr(seo_push.KeyGoogleServiceAccount, "")
	var sa struct {
		ClientEmail string `json:"client_email"`
	}
	_ = json.Unmarshal([]byte(googleJSON), &sa)

	c.JSON(http.StatusOK, gin.H{
		"llm": gin.H{
			"base_url": cfg.BaseURL, "model": cfg.Model, "temperature": cfg.Temperature, "max_tokens": cfg.MaxTokens,
			"api_key_set": cfg.APIKey != "", "api_key_masked": maskKey(cfg.APIKey),
		},
		"push": gin.H{
			"google_configured":   googleJSON != "",
			"google_client_email": sa.ClientEmail,
		},
		"content": gin.H{
			"cover_image_template": h.repos.Settings.GetOr(scheduler.KeyCoverTemplate, ""),
			"keyword_blacklist":    h.repos.Settings.GetOr(scheduler.KeyKeywordBlacklist, ""),
		},
		"image": gin.H{
			"base_url":       h.repos.Settings.GetOr(scheduler.KeyImageAIBaseURL, ""),
			"model":          h.repos.Settings.GetOr(scheduler.KeyImageAIModel, ""),
			"api_key_set":    h.repos.Settings.GetOr(scheduler.KeyImageAIAPIKey, "") != "",
			"api_key_masked": maskKey(h.repos.Settings.GetOr(scheduler.KeyImageAIAPIKey, "")),
			"styles":         []string{"dark_stream", "neon", "minimal", "comic", "tech", "warm"},
		},
	})
}

func (h *Handler) UpdateSettings(c *gin.Context) {
	var in settingsPayload
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	kv := map[string]string{}

	l := in.LLM
	if l.BaseURL != "" {
		kv[llm.KeyBaseURL] = strings.TrimSpace(l.BaseURL)
	}
	if l.Model != "" {
		kv[llm.KeyModel] = strings.TrimSpace(l.Model)
	}
	storedKey := h.repos.Settings.GetOr(llm.KeyAPIKey, "")
	if l.ClearAPIKey {
		kv[llm.KeyAPIKey] = ""
	} else if k := strings.TrimSpace(l.APIKey); k != "" && !isMaskedSecret(k, storedKey) {
		kv[llm.KeyAPIKey] = k
	}
	if l.Temperature < 0 || l.Temperature > 2 {
		fail(c, http.StatusBadRequest, "temperature must be between 0 and 2")
		return
	}
	kv[llm.KeyTemperature] = strconv.FormatFloat(l.Temperature, 'f', -1, 64)
	if l.MaxTokens < 0 {
		l.MaxTokens = 0
	}
	kv[llm.KeyMaxTokens] = strconv.Itoa(l.MaxTokens)

	if in.Push.ClearGoogleServiceAccount {
		kv[seo_push.KeyGoogleServiceAccount] = ""
	} else if g := strings.TrimSpace(in.Push.GoogleServiceAccountJSON); g != "" {
		var sa struct {
			ClientEmail string `json:"client_email"`
			PrivateKey  string `json:"private_key"`
		}
		if err := json.Unmarshal([]byte(g), &sa); err != nil || sa.ClientEmail == "" || sa.PrivateKey == "" {
			fail(c, http.StatusBadRequest, "invalid Google service account JSON (needs client_email and private_key)")
			return
		}
		kv[seo_push.KeyGoogleServiceAccount] = g
	}
	kv[scheduler.KeyCoverTemplate] = strings.TrimSpace(in.Content.CoverImageTemplate)
	kv[scheduler.KeyKeywordBlacklist] = strings.TrimSpace(in.Content.KeywordBlacklist)
	kv[scheduler.KeyImageAIBaseURL] = strings.TrimSpace(in.Image.BaseURL)
	kv[scheduler.KeyImageAIModel] = strings.TrimSpace(in.Image.Model)
	storedImageKey := h.repos.Settings.GetOr(scheduler.KeyImageAIAPIKey, "")
	if in.Image.ClearAPIKey {
		kv[scheduler.KeyImageAIAPIKey] = ""
	} else if k := strings.TrimSpace(in.Image.APIKey); k != "" && !isMaskedSecret(k, storedImageKey) {
		kv[scheduler.KeyImageAIAPIKey] = k
	}

	if err := h.repos.Settings.SetMany(kv); err != nil {
		serverError(c, err)
		return
	}
	h.GetSettings(c)
}

// TestLLM sends a tiny request using the posted (or stored) credentials.
func (h *Handler) TestLLM(c *gin.Context) {
	var in llmSettings
	_ = c.ShouldBindJSON(&in)
	cfg := llm.ConfigFromSettings(h.repos.Settings.Get)
	if in.BaseURL != "" {
		cfg.BaseURL = in.BaseURL
	}
	if k := strings.TrimSpace(in.APIKey); k != "" && !isMaskedSecret(k, cfg.APIKey) {
		cfg.APIKey = k
	}
	if in.Model != "" {
		cfg.Model = in.Model
	}
	cfg.MaxTokens = 32

	client := llm.NewClient(cfg)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	start := time.Now()
	reply, err := (&llm.Generator{Client: client}).Ping(ctx)
	res := gin.H{"endpoint": client.Endpoint(), "model": cfg.Model, "latency_ms": time.Since(start).Milliseconds()}
	if err != nil {
		res["ok"], res["error"] = false, err.Error()
	} else {
		res["ok"], res["reply"] = true, reply
	}
	c.JSON(http.StatusOK, res)
}
