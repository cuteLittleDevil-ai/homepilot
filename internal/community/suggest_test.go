package community

import (
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestSuggestionsPreserveEvidence(t *testing.T) {
	idx := NewIndex([]Entry{{SKUs: []string{"MJWSD05MMC", "MJWSD055MMC"}, Models: []string{"test.th"}}, {SKUs: []string{"MCCGQ02HL"}, Models: []string{"test.door"}}})
	pages := []mishop.PageText{
		{Text: "产品型号 MCCGQ02HL"},
		{Position: 1, Text: "商品推荐 MCCGQ02HL"},
		{Position: 2, URL: "https://example.org/spec", Text: "产品型号 产品尺寸 MJWSDO5MMC MCCGQ02HL CR2032 GB/T18801-2022 iOS14"},
		{Position: 3, Text: "产品型号 MCCGQ02HL MJWSDOS5MMC"},
	}
	got := idx.Suggestions(" MJWSDO5MMC ", pages)
	if len(got) != 4 || len(got[0].Matches) != 0 || got[0].Similar {
		t.Fatalf("manual SKU or noise: %+v", got)
	}
	if got[1].Code != "MJWSDO5MMC" || !got[1].Similar || len(got[1].Matches) != 1 || got[1].URL != pages[2].URL {
		t.Fatalf("near hit: %+v", got[1])
	}
	if got[2].Position != 2 || got[2].Similar || len(got[2].Matches) != 1 {
		t.Fatalf("exact hit: %+v", got[2])
	}
	if len(got[3].Matches) > 0 {
		t.Fatal("multiple character changes must not match")
	}
}

func TestSwitchConflicts(t *testing.T) {
	idx := NewIndex([]Entry{{Name: "Wall Switch (2 Gang)", Models: []string{"xiaomi.switch.w2"}}})
	if idx.Conflict("小米智能开关 单开", "xiaomi.switch.w2", 0) == "" || idx.Conflict("小米智能开关 双开", "xiaomi.switch.w2", 2) != "" {
		t.Fatal("community gang count")
	}
	if idx.Conflict("小米智能开关2（三开）", "xiaomi.switch.2w1", 1) == "" || idx.Conflict("小米智能开关", "xiaomi.switch.2w1", 1) != "" {
		t.Fatal("MIoT channel count")
	}
}
