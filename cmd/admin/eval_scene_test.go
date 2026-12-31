package main

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestEvalSceneSnapshot(t *testing.T) {
	if len(evalSets["test"]) != 16 || len(evalSets["scene"]) != 12 {
		t.Fatal("unexpected catalog size")
	}
	for _, q := range evalSets["scene"] {
		if q.Scene == nil || len(q.Scene.Expected) == 0 || q.Scene.Required == "" || q.Scene.Forbidden == "" || len(q.Scene.Roles) == 0 {
			t.Fatal(q)
		}
	}
	r := evalReport{Split: "scene", Adaptive: true}
	r.freeze([]evalProduct{{ID: "a", Name: "人体传感器", Codes: []string{"motion-detected"}}, {ID: "b", Name: "智能吸顶灯", Codes: []string{"on"}}, {ID: "c", Name: "无关商品"}})
	c := &r.Cases[0]
	if !slices.Equal(c.Gold, []string{"a", "b"}) {
		t.Fatal(c.Gold)
	}
	if r.applyReview(0, evalReview{Query: c.Query, ReviewedAt: "now", Gold: []string{"c"}}) == nil {
		t.Fatal("unrelated item accepted")
	}
	if r.applyReview(0, evalReview{Query: "换题", ReviewedAt: "now", Gold: []string{"a"}}) == nil {
		t.Fatal("changed scenario accepted")
	}
	tr := recommendationTrace{Routing: &routingDecision{Routes: []string{"KG-RAG", "Vector + Hybrid", "LightRAG"}}, Recall: []recallRoute{
		{Name: "Vector", ids: []string{"a"}}, {Name: "Hybrid", Skipped: true}, {Name: "KG-RAG", Message: "缺图", ids: []string{"b"}}, {Name: "LightRAG", ids: []string{"b"}},
	}}
	if err := r.record(recommendationAnswer{Trace: tr, Items: []recommendedProduct{{ID: "a"}}}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var saved evalReport
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	s := saved.Cases[0].Scene
	if s.RouteOK == nil || !*s.RouteOK || !s.LightUsed || !s.Roles[0].Recommended || s.Roles[1].Recommended || !slices.Equal(s.Roles[1].Sources, []string{"LightRAG"}) {
		t.Fatal(s)
	}
	if evalSets["scene"][0].Scene.RouteOK != nil || len(evalSets["scene"][0].Scene.Roles[0].IDs) != 0 {
		t.Fatal("shared fixture mutated")
	}
}

func TestEvalSceneFallbackAndMissingEvidence(t *testing.T) {
	spec := evalSets["scene"][0].Scene
	s := spec.freeze(nil)
	tr := recommendationTrace{Routing: &routingDecision{Routes: []string{"Vector + Hybrid", "LightRAG"}, Fallback: "补检"}, Recall: []recallRoute{{Name: "LightRAG", Message: "缺图"}}}
	s.score(tr, nil, nil)
	if s.RouteOK == nil || *s.RouteOK || s.LightUsed || s.Roles[0].Recommended {
		t.Fatal(s)
	}
	s = spec.freeze([]evalProduct{{ID: "a", Name: "人体传感器", Codes: []string{"motion-detected"}}})
	s.score(recommendationTrace{Recall: []recallRoute{{Name: "LightRAG", ids: []string{"1", "1", "2", "3", "4", "5", "6", "a"}}}}, []string{"a"}, []string{"a"})
	if s.RouteOK != nil || len(s.Roles[0].Sources) != 0 || !s.Roles[0].Recommended {
		t.Fatal(s)
	}
}
