package main

import (
	"slices"
	"testing"
)

func TestAdaptiveRouting(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"查找 XMQBKG06LM", []string{"正式目录"}},
		{"xiaomi.light.thin02 支持调光吗", []string{"正式目录"}},
		{"150 元以内支持双击的开关", []string{"KG-RAG"}},
		{"有没有人", []string{"KG-RAG"}},
		{"夜里起床看不清", []string{"Vector + Hybrid"}},
		{"让开关双击联动另一盏灯", []string{"Vector + Hybrid", "KG-RAG", "LightRAG"}},
	} {
		if got := planRetrieval(tc.query).sources(); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %v", tc.query, got)
		}
	}
}

func TestAdaptiveSupplement(t *testing.T) {
	for _, tc := range []struct {
		query             string
		failed            bool
		matches, eligible int
		want              string
	}{
		{"双击", false, 0, 0, ""},
		{"双击", false, 1, 1, ""},
		{"双击", false, 1, 2, "Vector + Hybrid"},
		{"双击", false, 3, 4, "Vector + Hybrid"},
		{"双击", true, 0, 1, "Vector + Hybrid"},
		{"1 元以内的开关", false, 0, 0, ""},
		{"老人起夜", false, 0, 10, "LightRAG"},
		{"老人起夜", true, 0, 10, "LightRAG"},
		{"老人起夜", false, 1, 10, ""},
		{"跨设备联动", true, 0, 1, ""},
	} {
		extra, reason := planRetrieval(tc.query).supplement(tc.failed, tc.matches, tc.eligible)
		if (reason == "") != (tc.want == "") || reason != "" && !slices.Equal(extra.sources(), []string{tc.want}) {
			t.Errorf("%+v: %s %v", tc, reason, extra)
		}
	}
}

func TestAdaptiveEvaluation(t *testing.T) {
	r := evalReport{Adaptive: true, Version: 2, Snapshot: "a", Split: "dev"}
	r.freeze([]evalProduct{{ID: "p", SKU: "XMQBKG05LM"}})
	a := recommendationAnswer{Version: 2, Trace: recommendationTrace{Recall: make([]recallRoute, 4), Snapshot: "a", ServerMS: 51}, Items: []recommendedProduct{{ID: "p"}}}
	if r.record(a) == nil || r.Done != 0 {
		t.Fatal("missing decision accepted")
	}
	a.Trace.Routing = &routingDecision{Routes: []string{"正式目录"}}
	if err := r.record(a); err != nil {
		t.Fatal(err)
	}
	if len(r.Metrics) != 1 || r.Metrics[0].Hit != 1 || r.Metrics[0].P95 != 51 || r.Cases[0].Routing == nil {
		t.Fatal(r.Metrics)
	}
}

func TestAdaptiveDecisionTrace(t *testing.T) {
	for _, tc := range []struct{ query, check string }{
		{"查找 XMQBKG06LM", "识别型号「xmqbkg06lm」"},
		{"开关联动灯光", "命中关联词「联动」"},
		{"怎么检测房间有没有人", "命中能力「人体存在」"},
		{"夜间起床", "未命中能力词"},
	} {
		if p := planRetrieval(tc.query); !slices.Contains(p.checks, tc.check) {
			t.Errorf("%s: %v", tc.query, p.checks)
		}
	}
	for _, tc := range []struct {
		query             string
		matches, eligible int
		failed            bool
		status            string
	}{
		{"双击", 4, 4, false, "跳过"},
		{"夜间起床", 1, 0, false, "跳过"},
		{"1 元以内的开关", 0, 0, false, "跳过"},
		{"夜间起床", 0, 1, false, "补检执行"},
		{"夜间起床", 0, 0, true, "补检执行"},
	} {
		p := planRetrieval(tc.query)
		extra, reason := p.supplement(tc.failed, tc.matches, tc.eligible)
		d := routingDecision{Fallback: reason}
		d.recordCheck(p, extra, tc.failed, tc.matches, tc.eligible)
		if extra.light {
			d.recordLight(recallRoute{Count: 2, MS: 10})
		}
		if d.LightStatus != tc.status || d.Review == "" || d.LightDetail == "" {
			t.Errorf("%+v: %+v", tc, d)
		}
	}
	d := routingDecision{}
	d.recordLight(recallRoute{})
	if d.LightStatus != "首轮执行" {
		t.Fatal(d)
	}
	d.recordLight(recallRoute{Message: "图谱不可用"})
	if d.LightStatus != "未参与排名" || d.LightDetail != "图谱不可用" {
		t.Fatal(d)
	}
}

func TestAdaptiveReportRounds(t *testing.T) {
	tr := recommendationTrace{Routing: &routingDecision{Routes: []string{"KG-RAG", "Vector + Hybrid"}}, Recall: []recallRoute{
		{Name: "Vector", Skipped: true}, {Name: "Hybrid", Skipped: true}, {Name: "KG-RAG", ids: []string{"a", "a", "b"}}, {Name: "LightRAG", Skipped: true},
	}}
	products := []recommendedProduct{{ID: "a"}, {ID: "b"}}
	tr.step("并行召回", "KG-RAG")
	tr.fuse(slices.Clone(products))
	tr.recordRound(retrievalPlan{graph: true})
	tr.Filters = []filterStep{{"品名包含", "开关", 2, 1}}
	tr.step("条件筛选", "")
	tr.Filters = nil
	tr.Recall[0] = recallRoute{Name: "Vector", ids: []string{"b"}}
	tr.Recall[1] = recallRoute{Name: "Hybrid", Message: "证据异常", ids: []string{"c"}}
	tr.step("并行召回", "Vector + Hybrid")
	tr.fuse(slices.Clone(products))
	tr.recordRound(retrievalPlan{index: true})
	r := evalReport{Adaptive: true, Split: "dev"}
	r.freeze([]evalProduct{{ID: "a"}, {ID: "b"}})
	if err := r.record(recommendationAnswer{Trace: tr}); err != nil {
		t.Fatal(err)
	}
	steps := r.Cases[0].Steps
	if len(steps) != 3 || len(steps[0].Routes) != 1 || !slices.Equal(steps[0].Routes[0].IDs, []string{"a", "b"}) || tr.Recall[2].Count != 2 || len(steps[1].Filters) != 1 {
		t.Fatal(steps)
	}
	extra := steps[2].Routes
	if len(extra) != 2 || extra[0].Name != "Vector" || extra[1].Message == "" || len(extra[1].IDs) != 0 {
		t.Fatal(extra)
	}
}
