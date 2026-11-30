package api

import (
	"reflect"
	"testing"

	"github.com/woo/ai-seo-system/internal/model"
)

func TestMaskKeyAndIsMaskedSecret(t *testing.T) {
	if maskKey("") != "" {
		t.Errorf("empty mask = %q", maskKey(""))
	}
	if maskKey("short") != "****" {
		t.Errorf("short mask = %q", maskKey("short"))
	}
	if got := maskKey("my_secret_a1b2"); got != "****a1b2" {
		t.Errorf("long mask = %q, want ****a1b2", got)
	}
	if !isMaskedSecret("****a1b2", "my_secret_a1b2") {
		t.Error("maskKey output should be detected as masked")
	}
	if isMaskedSecret("brand_new_secret", "my_secret_a1b2") {
		t.Error("new secret should not be treated as masked")
	}
}

func TestExpandDramaTitles(t *testing.T) {
	cnItems, cnCount := ExpandDramaTitles([]string{"《契约新娘》", "契约新娘", "  "}, 1, model.MarketCN, "", 5)
	if cnCount != 1 {
		t.Fatalf("cn titles = %d, want 1", cnCount)
	}
	var gotCN []string
	for _, k := range cnItems {
		gotCN = append(gotCN, k.Keyword)
		if k.ClusterGroup != "契约新娘" || k.Priority != 5 {
			t.Errorf("cn item meta: %+v", k)
		}
	}
	wantCN := []string{
		"《契约新娘》大结局是什么",
		"《契约新娘》剧情介绍",
		"《契约新娘》演员表男女主是谁",
		"《契约新娘》全集分集剧情",
	}
	if !reflect.DeepEqual(gotCN, wantCN) {
		t.Errorf("cn keywords = %v, want %v", gotCN, wantCN)
	}

	glItems, glCount := ExpandDramaTitles([]string{"Contract Bride", "contract bride"}, 2, model.MarketGlobal, "Romance", 0)
	if glCount != 1 {
		t.Fatalf("global titles = %d, want 1", glCount)
	}
	var gotGL []string
	for _, k := range glItems {
		gotGL = append(gotGL, k.Keyword)
		if k.ClusterGroup != "Romance" {
			t.Errorf("global cluster = %q, want Romance", k.ClusterGroup)
		}
	}
	wantGL := []string{
		"where to watch Contract Bride full episodes",
		"Contract Bride ending explained",
		"Contract Bride cast and characters",
		"Contract Bride review and plot",
	}
	if !reflect.DeepEqual(gotGL, wantGL) {
		t.Errorf("global keywords = %v, want %v", gotGL, wantGL)
	}
	if glItems[0].Intent != model.IntentCommercial || glItems[1].Intent != model.IntentInformational {
		t.Errorf("intents = %s, %s", glItems[0].Intent, glItems[1].Intent)
	}
}
