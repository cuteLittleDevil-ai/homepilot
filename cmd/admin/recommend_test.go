package main

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRecommendInvalidInput(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, body := range []string{`{"query":"双击"}`, `{"version":1,"query":" "}`, `{"version":-1,"query":"开关"}`, `{"version":1,"query":"` + strings.Repeat("问", 201) + `"}`} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/releases/recommend", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("status=%d", w.Code)
		}
	}
}

func TestRecommendPublishedEvidence(t *testing.T) {
	price := int64(12900)
	products := []recommendedProduct{
		{ID: "a", Name: "智能开关", Model: "xiaomi.switch.pro3", SKU: "XMQBKG06LM", Price: &price},
		{ID: "b", Name: "智能开关", Price: &price},
		{ID: "c", Name: "智能开关"},
		{ID: "d", Name: "门锁", Price: &price},
	}
	members := map[string][]string{"a": {"double-click", "long-press"}, "b": {"click"}, "c": {"double-click"}, "d": {"double-click"}}
	for _, tc := range []struct{ q, want string }{
		{"129 元以内，哪些开关支持双击？", "a"}, {"预算 128.99 元的开关", ""}, {"低于129元的开关", ""},
		{"开关支持长按和双击", "a"}, {"开关支持双击", "ac"}, {"开关支持单击和双击", ""},
		{"xiaomi.switch.pro3", "a"}, {"xmqbkg06lm", "a"}, {"xiaomi.switch.unknown", ""},
	} {
		got := ""
		for _, p := range new(recommendationTrace).filterProducts(tc.q, products, members) {
			got += p.ID
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.q, got, tc.want)
		}
	}
	if len(new(recommendationTrace).filterProducts("双击", products, map[string][]string{})) != 0 {
		t.Fatal("matched a capability absent from release")
	}
}

func TestRecommendRanking(t *testing.T) {
	items := []recommendedProduct{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	got := new(recommendationTrace).rankProducts(items, []float64{.62, .88, .81, .79})
	if len(got) != 3 || got[0].ID != "b" || got[2].ID != "d" {
		t.Fatalf("unexpected order %v", got)
	}
	if len(new(recommendationTrace).rankProducts([]recommendedProduct{{ID: "a"}}, []float64{.2})) != 0 {
		t.Fatal("irrelevant product recommended")
	}
}

func TestRecommendTrace(t *testing.T) {
	price, high := int64(9000), int64(18000)
	products := []recommendedProduct{
		{ID: "a", Name: "单开开关", Price: &price},
		{ID: "b", Name: "双开开关", Price: &price},
		{ID: "c", Name: "开关", Price: &high},
		{ID: "d", Name: "夜灯", Price: &price},
		{ID: "e", Name: "开关", Price: &price},
	}
	var trace recommendationTrace
	items := trace.filterProducts("100元以内支持双击的开关", products, map[string][]string{"a": {"double-click"}, "b": {"double-click"}})
	want := []filterStep{{"预算", "100元以内", 5, 4}, {"品名包含", "开关", 4, 3}, {"图谱声明", "双击", 3, 2}}
	if !slices.Equal(trace.Filters, want) || len(items) != 2 {
		t.Fatalf("filters %v items %v", trace.Filters, items)
	}
	ranked := trace.rankProducts(items, []float64{0.5, 0.75})
	if len(ranked) != 1 || ranked[0].ID != "b" || ranked[0].Similarity != 0.75 || ranked[0].Score != 1.75 || trace.MinScore != 1.62 {
		t.Fatalf("ranking %v min %v", ranked, trace.MinScore)
	}
	var empty recommendationTrace
	if len(empty.filterProducts("20元以内的开关", products, nil)) != 0 || empty.Filters[0].After != 0 {
		t.Fatalf("missing empty stage %v", empty)
	}
}

func TestRecommendFusion(t *testing.T) {
	products := []recommendedProduct{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	tr := recommendationTrace{Recall: []recallRoute{
		{ids: []string{"a", "b", "a"}}, {ids: []string{"b", "c"}}, {ids: []string{"b"}}, {ids: []string{"c", "b"}},
	}}
	got := tr.fuse(products)
	if len(got) != 3 || len(tr.Fusion) != 3 || tr.Recall[0].Count != 2 || got[0].ID != "b" || got[0].Ranks != [4]int{2, 1, 1, 2} || got[0].FusionRank != 1 || got[2].ID != "a" || got[2].RRF != 1.0/61 {
		t.Fatalf("incorrect ranks or duplicate: %+v", got)
	}
	if math.Abs(got[0].RRF-(2.0/61+2.0/62)) > 1e-12 {
		t.Fatal(got[0].RRF)
	}
	ranked := tr.rankProducts(got, []float64{0.6, 0.61, 0.62})
	if ranked[0].ID != "b" || ranked[0].Score != 0.6+ranked[0].RRF {
		t.Fatalf("fusion ignored in final score: %+v", ranked)
	}
}

func TestRecommendFusionRejectsUnverifiedHits(t *testing.T) {
	tr := recommendationTrace{Recall: []recallRoute{
		{ids: []string{"a", "foreign"}}, {ids: []string{"b"}, Message: "unavailable"}, {ids: []string{"c"}}, {},
	}}
	pool := tr.fuse([]recommendedProduct{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	if len(pool) != 1 || pool[0].ID != "c" || pool[0].Ranks != [4]int{0, 0, 1, 0} || tr.Recall[0].Message == "" || tr.Recall[0].Count != 0 {
		t.Fatalf("unverified route in pool: %+v", tr)
	}
	if got := tr.filterProducts("双击", pool, map[string][]string{"c": {"click"}}); len(got) != 0 {
		t.Fatal("graph rank bypassed capability requirement")
	}
	if got := new(recommendationTrace).fuse([]recommendedProduct{{ID: "never recalled"}}); len(got) != 0 {
		t.Fatal("unranked product leaked")
	}
}

func TestRecommendSnapshotGuard(t *testing.T) {
	for _, body := range []string{
		`{"release":1,"snapshot":"current"}`, `{"release":2,"snapshot":"old"}`,
		`{"release":2,"snapshot":"current","vector":[],"hybrid":[]}`,
		`{"release":2,"snapshot":"current","vector":[{"doc":{"id":"x"},"version":"a"}],"hybrid":[{"doc":{"id":"x"},"version":"b"}]}`,
	} {
		var response map[string]json.RawMessage
		if err := json.Unmarshal([]byte(body), &response); err != nil {
			t.Fatal(err)
		}
		if (server{}).indexRanks(t.Context(), 2, "current", response, make([]recallRoute, 2)) == "" {
			t.Fatal("unverified snapshot accepted")
		}
	}
}
