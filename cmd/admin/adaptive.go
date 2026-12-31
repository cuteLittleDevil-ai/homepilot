package main

import (
	"fmt"
	"regexp"
	"strings"
)

type retrievalPlan struct {
	reason              string
	checks              []string
	index, graph, light bool
}

var complexQuery = regexp.MustCompile("联动|自动化|兼容|搭配|组合|配合|接入|相似|类似|自动(开|关|调|亮|控制)")

func planRetrieval(query string) retrievalPlan {
	q := normalizeQuestion(strings.ToLower(query))
	var p retrievalPlan
	if word := complexQuery.FindString(q); word != "" {
		p.checks = []string{"命中关联词「" + word + "」"}
	} else if len(miotModel.FindAllString(q, 2)) > 1 || len(retailPattern.FindAllString(q, 2)) > 1 {
		p.checks = []string{"匹配到多个型号片段"}
	}
	if len(p.checks) > 0 {
		p.reason = "关联场景，联合检索"
		p.index, p.graph, p.light = true, true, true
		return p
	}
	p.checks = []string{"未触发关联场景"}
	model := miotModel.FindString(q)
	if model == "" {
		model = retailPattern.FindString(q)
	}
	if model != "" {
		p.checks = append(p.checks, "识别型号「"+model+"」")
		p.reason = "精确型号，直接核对正式目录与能力"
		return p
	}
	p.checks = append(p.checks, "未识别型号")
	for _, f := range recommendationFeatures {
		if strings.Contains(q, f.label) {
			p.checks = append(p.checks, "命中能力「"+f.label+"」")
			p.reason = "明确能力，优先查询知识图谱"
			p.graph = true
			return p
		}
	}
	p.checks = append(p.checks, "未命中能力词")
	p.reason = "自然语言需求，优先语义与关键词检索"
	p.index = true
	return p
}

type routingDecision struct {
	Checks      []string `json:"checks,omitempty"`
	Review      string   `json:"review,omitempty"`
	LightStatus string   `json:"lightStatus,omitempty"`
	LightDetail string   `json:"lightDetail,omitempty"`
	Reason      string   `json:"reason"`
	Routes      []string `json:"routes"`
	Fallback    string   `json:"fallback,omitempty"`
	MS          float64  `json:"ms"`
}

// Count the shared Vector/Hybrid search only once.
func (p retrievalPlan) sources() []string {
	var names []string
	if p.index {
		names = append(names, "Vector + Hybrid")
	}
	if p.graph {
		names = append(names, "KG-RAG")
	}
	if p.light {
		names = append(names, "LightRAG")
	}
	if len(names) == 0 {
		return []string{"正式目录"}
	}
	return names
}

func (p retrievalPlan) supplement(failed bool, matches, eligible int) (retrievalPlan, string) {
	if p.light {
		return retrievalPlan{}, ""
	}
	if p.graph {
		if failed {
			return retrievalPlan{index: true}, "图谱召回失败，补查本地索引"
		}
		if eligible > 3 {
			return retrievalPlan{index: true}, "符合条件的商品超过 3 款，补查本地索引辅助排序"
		}
		if matches < min(3, eligible) {
			return retrievalPlan{index: true}, "图谱候选不足，补查本地索引"
		}
	} else if p.index && (failed || matches == 0 && eligible > 0) {
		return retrievalPlan{light: true}, "本地索引未提供可用推荐，补查 LightRAG"
	}
	return retrievalPlan{}, ""
}

// Capture the decision at execution time so historical reports do not depend on current rules.
func (d *routingDecision) recordCheck(plan, extra retrievalPlan, failed bool, matches, eligible int) {
	switch {
	case failed:
		d.Review = "首轮检索失败"
	case plan.graph:
		d.Review = fmt.Sprintf("目录符合条件 %d 款，图谱首轮保留 %d 款", eligible, matches)
	case matches == 0:
		d.Review = fmt.Sprintf("首轮无推荐，目录符合条件 %d 款", eligible)
	default:
		d.Review = fmt.Sprintf("本地索引经筛选和排序后推荐 %d 款", matches)
	}
	if extra.light {
		return
	}
	d.LightStatus = "跳过"
	switch {
	case plan.graph:
		d.LightDetail = "明确能力走图谱，补检只查本地索引。"
	case matches == 0:
		d.LightDetail = "目录中没有满足硬条件的商品，扩展检索也无法通过筛选。"
	default:
		d.LightDetail = "本地索引已给出可用推荐，无需补检。"
	}
}

func (d *routingDecision) recordLight(route recallRoute) {
	d.LightStatus = "首轮执行"
	if d.Fallback != "" {
		d.LightStatus = "补检执行"
	}
	d.LightDetail = fmt.Sprintf("召回 %d 款，耗时 %.1f ms。", route.Count, route.MS)
	if route.Message != "" {
		d.LightStatus = "未参与排名"
		d.LightDetail = route.Message
	}
}
