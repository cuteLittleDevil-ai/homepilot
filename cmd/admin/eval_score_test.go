package main

import (
	"math"
	"testing"
)

func TestEvalPredicates(t *testing.T) {
	q := evalQuestion{Name: "开关", Capability: "double-click", MaxFen: 7999}
	p := evalProduct{Name: "智能开关", Codes: []string{"double-click"}}
	if q.matches(p) {
		t.Fatal("missing price")
	}
	n := int64(8000)
	p.Price = &n
	if q.matches(p) {
		t.Fatal("strict upper bound")
	}
	n--
	if !q.matches(p) {
		t.Fatal("eligible product excluded")
	}
	p.Codes = []string{"click"}
	if q.matches(p) {
		t.Fatal("incorrect ability")
	}
	seen := map[string]bool{}
	for _, set := range evalSets {
		for _, v := range set {
			if v.Query == "" || seen[v.Query] || v.matches(evalProduct{}) {
				t.Fatalf("duplicate or unconstrained case: %s", v.Query)
			}
			seen[v.Query] = true
		}
	}
}

func TestEvalScores(t *testing.T) {
	r := evalReport{Version: 2, Split: "dev", Snapshot: "frozen"}
	r.freeze([]evalProduct{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	r.Cases = []evalCase{{Gold: []string{"a", "b"}}, {Gold: []string{}}, {Gold: []string{"c"}}}
	ans := recommendationAnswer{Version: 2, Trace: recommendationTrace{Snapshot: "other", ServerMS: 100,
		Recall: []recallRoute{{Name: "Vector", ids: []string{"a", "a", "c"}, MS: 5}, {Name: "Hybrid"}, {Name: "KG-RAG", Message: "no anchor"}, {Name: "LightRAG"}},
		Steps:  []recommendationStep{{Name: "RRF 融合", MS: 80}, {Name: "精排", MS: 20}},
		Fusion: []fusionRow{{ID: "a"}, {ID: "b"}}}, Items: []recommendedProduct{{ID: "a"}, {ID: "c"}}}
	if r.record(ans) == nil || r.Done != 0 {
		t.Fatal("snapshot not pinned")
	}
	ans.Trace.Snapshot = "frozen"
	if err := r.record(ans); err != nil {
		t.Fatal(err)
	}
	if len(r.Cases[0].Results[0].IDs) != 2 || r.Metrics[0].Recall != .5 || r.Metrics[4].Recall != 1 || r.Metrics[4].P50 != 80 || r.Metrics[5].Violations != 1 || r.Metrics[2].Notes != 1 {
		t.Fatal(r.Metrics)
	}
	ans.Items = nil
	ans.Trace.ServerMS = 200
	if err := r.record(ans); err != nil {
		t.Fatal(err)
	}
	final := r.Metrics[5]
	if final.Positive != 1 || final.EmptyCorrect != 1 || final.Hit != 1 || final.P50 != 150 || math.Abs(final.P95-195) > 1e-8 {
		t.Fatal(final)
	}
	ans.Items = []recommendedProduct{{ID: "other"}}
	if r.record(ans) == nil || r.Done != 2 {
		t.Fatal("foreign product accepted")
	}
	ans.Items = nil
	if err := r.record(ans); err != nil || r.Metrics[5].Hit != .5 || r.Metrics[5].Recall != .25 {
		t.Fatal(err, r.Metrics[5])
	}
}
