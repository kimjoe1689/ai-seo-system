package imagegen

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// AIConfig is an optional OpenAI-compatible /v1/images/generations client.
type AIConfig struct {
	BaseURL string
	APIKey  string
	Model   string
}

func (c AIConfig) enabled() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.APIKey) != ""
}

// Generate tries Mode 2 (AI) when configured, then falls back to Mode 1.
func Generate(ctx context.Context, req Request, ai AIConfig) (*Result, error) {
	if ai.enabled() {
		if r, err := generateAI(ctx, req, ai); err == nil && r != nil && len(r.PNG) > 0 {
			return r, nil
		}
	}
	return Render(req)
}

func generateAI(ctx context.Context, req Request, ai AIConfig) (*Result, error) {
	endpoint := strings.TrimRight(ai.BaseURL, "/") + "/v1/images/generations"
	model := ai.Model
	if model == "" {
		model = "dall-e-3"
	}
	prompt := fmt.Sprintf(
		"Original editorial cover art, 1200x630, no logos of real brands, no copyrighted characters. Title theme: %s. Site: %s. Style: %s. Clean typography space, high contrast.",
		req.Title, req.SiteName, NormalizeStyle(req.Style),
	)
	body, _ := json.Marshal(map[string]any{
		"model":           model,
		"prompt":          prompt,
		"n":               1,
		"size":            "1792x1024",
		"response_format": "b64_json",
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+ai.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 90 * time.Second}
	res, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("image api %d: %s", res.StatusCode, truncateRunes(string(raw), 200))
	}
	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, fmt.Errorf("image api: empty response")
	}
	var png []byte
	if parsed.Data[0].B64JSON != "" {
		png, err = base64.StdEncoding.DecodeString(parsed.Data[0].B64JSON)
		if err != nil {
			return nil, err
		}
	} else if parsed.Data[0].URL != "" {
		png, err = download(ctx, parsed.Data[0].URL)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("image api: no image payload")
	}
	if !bytes.HasPrefix(png, []byte{0x89, 0x50, 0x4e, 0x47}) {
		return Render(req)
	}
	sum := md5.Sum(png)
	hexSum := hex.EncodeToString(sum[:])
	return &Result{PNG: png, MD5: hexSum, FileHash: hexSum[:16]}, nil
}

func download(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("download image: %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}
