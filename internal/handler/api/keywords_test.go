package api

import (
	"strings"
	"testing"
)

func TestParseKeywordCSV(t *testing.T) {
	in := "\ufeffkeyword,intent,cluster_group,priority\n" +
		"best crm software,commercial,CRM,10\n" +
		"  what is a crm  \n" +
		"Best CRM Software\n" + // duplicate (case-insensitive)
		"\n" +
		"\"crm, for small teams\",informational,CRM,\n"
	items, _, blocked, err := ParseKeywordCSV(strings.NewReader(in), 7, "informational", "default", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if blocked != 0 {
		t.Fatalf("blocked = %d", blocked)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 keywords, got %d: %+v", len(items), items)
	}
	if items[0].Intent != "commercial" || items[0].Priority != 10 || items[0].ClusterGroup != "CRM" || items[0].SiteID != 7 {
		t.Errorf("row 0 wrong: %+v", items[0])
	}
	if items[1].Keyword != "what is a crm" || items[1].ClusterGroup != "default" {
		t.Errorf("row 1 wrong: %+v", items[1])
	}
	if items[2].Keyword != "crm, for small teams" {
		t.Errorf("row 2 wrong: %+v", items[2])
	}
}
