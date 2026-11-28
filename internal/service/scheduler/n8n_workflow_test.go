package scheduler

import (
	"encoding/json"
	"html"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

const (
	n8nWorkflowPath = "../../../automation/n8n/ai-seo-to-telegram-x.json"
	sopPath         = "../../../docs/automation-sop.html"
)

type n8nWorkflow struct {
	Name  string `json:"name"`
	Nodes []struct {
		Name        string                    `json:"name"`
		Type        string                    `json:"type"`
		TypeVersion float64                   `json:"typeVersion"`
		Position    []float64                 `json:"position"`
		Parameters  map[string]any            `json:"parameters"`
		Credentials map[string]map[string]any `json:"credentials"`
		WebhookID   string                    `json:"webhookId"`
	} `json:"nodes"`
	Connections map[string]struct {
		Main [][]struct {
			Node string `json:"node"`
		} `json:"main"`
	} `json:"connections"`
}

func loadWorkflow(t *testing.T) (n8nWorkflow, []byte) {
	t.Helper()
	raw, err := os.ReadFile(n8nWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var wf n8nWorkflow
	if err := json.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("workflow is not valid JSON: %v", err)
	}
	return wf, raw
}

// collectStrings returns every string inside a decoded JSON value.
func collectStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case map[string]any:
		for _, e := range x {
			collectStrings(e, out)
		}
	case []any:
		for _, e := range x {
			collectStrings(e, out)
		}
	}
}

func TestN8nWorkflowStructure(t *testing.T) {
	wf, _ := loadWorkflow(t)
	byName := map[string]int{}
	for i, n := range wf.Nodes {
		if n.Name == "" || n.Type == "" || n.TypeVersion == 0 || len(n.Position) != 2 || n.Parameters == nil {
			t.Errorf("node %d is incomplete: %+v", i, n)
		}
		if _, dup := byName[n.Name]; dup {
			t.Errorf("duplicate node name %q", n.Name)
		}
		byName[n.Name] = i
	}
	for from, c := range wf.Connections {
		if _, ok := byName[from]; !ok {
			t.Errorf("connection from unknown node %q", from)
		}
		for _, out := range c.Main {
			for _, to := range out {
				if _, ok := byName[to.Node]; !ok {
					t.Errorf("connection %q -> unknown node %q", from, to.Node)
				}
			}
		}
	}

	// Webhook -> Telegram -> IF (true) -> Code -> X
	wantChain := []string{"n8n-nodes-base.webhook", "n8n-nodes-base.telegram", "n8n-nodes-base.if", "n8n-nodes-base.code", "n8n-nodes-base.twitter"}
	var start string
	for _, n := range wf.Nodes {
		if n.Type == wantChain[0] {
			start = n.Name
		}
	}
	cur := start
	for i, typ := range wantChain {
		n := wf.Nodes[byName[cur]]
		if n.Type != typ {
			t.Fatalf("chain step %d is %s (%q), want %s", i, n.Type, cur, typ)
		}
		if i == len(wantChain)-1 {
			break
		}
		outs := wf.Connections[cur].Main
		if len(outs) == 0 || len(outs[0]) != 1 {
			t.Fatalf("%q must have exactly one main output on branch 0", cur)
		}
		cur = outs[0][0].Node
	}

	hook := wf.Nodes[byName[start]]
	if hook.Parameters["path"] != "ai-seo-publish" || hook.Parameters["httpMethod"] != "POST" || hook.WebhookID == "" {
		t.Errorf("webhook node: %v", hook.Parameters)
	}
	for _, n := range wf.Nodes {
		switch n.Type {
		case "n8n-nodes-base.telegram":
			if n.Credentials["telegramApi"] == nil {
				t.Error("telegram node needs a credential placeholder")
			}
		case "n8n-nodes-base.twitter":
			if n.Credentials["twitterOAuth2Api"] == nil {
				t.Error("X node needs a credential placeholder")
			}
		case "n8n-nodes-base.if":
			raw, _ := json.Marshal(n.Parameters)
			for _, want := range []string{"target_market", `"global"`, "x_thread", `"notEmpty"`, "body.test"} {
				if !strings.Contains(string(raw), want) {
					t.Errorf("IF conditions miss %s: %s", want, raw)
				}
			}
		}
	}
}

// Every `body.<path>` the workflow reads must exist in the payload Go sends.
func TestN8nWorkflowMatchesPayload(t *testing.T) {
	_, raw := loadWorkflow(t)
	var doc any
	_ = json.Unmarshal(raw, &doc)
	var strs []string
	collectStrings(doc, &strs)

	now := time.Now()
	site := &model.Site{Domain: "a.example", TargetMarket: model.MarketGlobal}
	art := &model.Article{Title: "t", Slug: "s", PublishedAt: &now, Social: &model.SocialPack{XThread: []string{"x"}}}
	var payloads []map[string]any
	for _, p := range []WebhookPayload{
		buildWebhookPayload(EventArticlePublished, site, art, "https://a.example/post/s"),
		BuildTestWebhookPayload(site, "https://a.example"),
	} {
		b, _ := EncodePayload(p)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		payloads = append(payloads, m)
	}
	resolves := func(path string) bool {
		for _, m := range payloads {
			var cur any = m
			ok := true
			for _, k := range strings.Split(path, ".") {
				obj, isObj := cur.(map[string]any)
				if !isObj {
					ok = false
					break
				}
				if cur, ok = obj[k]; !ok {
					break
				}
			}
			if ok {
				return true
			}
		}
		return false
	}

	ref := regexp.MustCompile(`\bbody\.([a-z_]+(?:\.[a-z_]+)*)`)
	seen := map[string]bool{}
	for _, s := range strs {
		for _, m := range ref.FindAllStringSubmatch(s, -1) {
			seen[m[1]] = true
		}
	}
	for _, want := range []string{"site.target_market", "article.url", "article.title", "social_snippets.x_thread"} {
		if !seen[want] {
			t.Errorf("workflow never reads body.%s", want)
		}
	}
	for p := range seen {
		if !resolves(p) {
			t.Errorf("workflow reads body.%s, which the webhook payload does not contain", p)
		}
	}
}

// The SOP embeds the workflow for copy/paste; it must stay identical to the file.
func TestSOPEmbedsCurrentWorkflow(t *testing.T) {
	_, raw := loadWorkflow(t)
	page, err := os.ReadFile(sopPath)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)<code id="n8n-json">(.*?)</code>`).FindSubmatch(page)
	if m == nil {
		t.Fatal(`SOP has no <code id="n8n-json"> block`)
	}
	var embedded, file any
	if err := json.Unmarshal([]byte(html.UnescapeString(string(m[1]))), &embedded); err != nil {
		t.Fatalf("embedded workflow is not valid JSON: %v", err)
	}
	_ = json.Unmarshal(raw, &file)
	if !reflect.DeepEqual(embedded, file) {
		t.Error("docs/automation-sop.html embeds an outdated copy of automation/n8n/ai-seo-to-telegram-x.json")
	}
}
