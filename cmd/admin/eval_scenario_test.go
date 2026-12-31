package main

import (
	"os"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

// Candidate labels frozen before retrieval from V2 capability and price predicates.
// Keep these probes separate from human reviews and the held-out catalog questions.
func TestEvalV2Scenarios(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_RELEASE_RAG") != "1" {
		t.Skip("requires local V2 retrieval services")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := catalog.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := server{db: db}
	const snapshot = "e9a3cd6f51bbf547fac332225a13e2a6eabf97ed4697658421e8b54831f193a5"
	current, err := indexSnapshot(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if current != snapshot {
		t.Fatalf("V2 snapshot changed (%s), review scenario labels before comparing", current)
	}
	products, err := s.evalProducts(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	r := evalReport{Version: 2, Snapshot: snapshot, Split: "scenario"}
	r.freeze(products)
	probes := []struct {
		query string
		want  []string
	}{
		{"爸妈坐着看电视，想知道客厅里还有没有人，不是只检测走动。要买什么？", []string{"小米人在传感器Pro 白色"}},
		{"出租屋想单独统计电暖器用了几度电，买哪个插座？", []string{"小米智能插座4"}},
		{"孩子写作业嫌灯太刺眼，想买盏能把亮度调低的台灯，最多花 199 元。", []string{"米家台灯 2"}},
		{"孩子写作业嫌灯太刺眼，想买盏能把亮度调低的台灯，必须低于 199 元。", []string{}},
		{"卧室太干，想自己指定湿度数值，三百二十元内有合适的加湿器吗？", []string{"米家无雾加湿器3 400mL/h"}},
		{"走廊有人走过时我想检测到，哪款传感器能发现这个动作？", []string{"小米人体传感器2S"}},
		{"只剩五十块钱，想买个能判断房里还有没有人的传感器。", []string{}},
		{"卧室的吸顶灯想在暖黄光和冷白光之间切换，有哪些选择？", []string{"米家智能吸顶灯Pro 客厅版", "米家智能吸顶灯Pro 卧室版", "米家吸顶灯Pro 超薄 L100", "米家吸顶灯Pro 超薄 D60", "米家吸顶灯Pro 超薄 D50"}},
	}
	for _, p := range probes {
		c := evalCase{Query: p.query, Gold: []string{}}
		for _, name := range p.want {
			var matches []string
			for id, n := range r.Names {
				if n == name {
					matches = append(matches, id)
				}
			}
			if len(matches) != 1 {
				t.Fatalf("%s: expected one V2 variant, found %d", name, len(matches))
			}
			c.Gold = append(c.Gold, matches[0])
		}
		r.Cases = append(r.Cases, c)
	}
	final := len(r.Metrics) - 1
	for i, c := range r.Cases {
		status, a := s.runRecommendation(ctx, recommendationRequest{Version: r.Version, Query: c.Query})
		if status != 200 {
			t.Fatalf("S%02d: %d %s", i+1, status, a.Error)
		}
		if err := r.record(a); err != nil {
			t.Fatal(err)
		}
		if got, want := r.Cases[i].Results[final].Matches, min(len(c.Gold), r.Metrics[final].K); got < want {
			t.Errorf("S%02d matched %d of %d reachable reference products", i+1, got, want)
		}
		var got []string
		for _, item := range a.Items {
			got = append(got, item.Name)
		}
		t.Logf("S%02d %s 参考 %q 实际 %q", i+1, c.Query, probes[i].want, got)
	}
	for _, m := range r.Metrics {
		t.Logf("%s@%d Recall %.2f%% Hit %.2f%% 正确留空 %d/%d 返回集外商品 %d/%d 未参与 %d P95 %.0f ms", m.Name, m.K, m.Recall*100, m.Hit*100, m.EmptyCorrect, r.Done-m.Positive, m.Violations, r.Done, m.Notes, m.P95)
	}
	// The initial V2 run had five cases with extra items, including one empty-answer miss.
	if m := r.Metrics[final]; m.Violations > 5 || m.EmptyCorrect < 1 {
		t.Errorf("V2 regression: %d cases with extra items, %d correct abstentions", m.Violations, m.EmptyCorrect)
	}
}
