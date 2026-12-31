package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

const recallLimit = 10

type recallRoute struct {
	Name    string  `json:"name"`
	Skipped bool    `json:"skipped,omitempty"`
	MS      float64 `json:"ms"`
	Count   int     `json:"count"`
	Message string  `json:"message,omitempty"`
	ids     []string
}

type fusionScore struct {
	Ranks      [4]int  `json:"ranks"`
	RRF        float64 `json:"rrf"`
	FusionRank int     `json:"fusionRank"`
}

type fusionRow struct {
	fusionScore
	ID       string `json:"id"`
	Name     string `json:"name"`
	Eligible bool   `json:"eligible"`
}

// Vector and Hybrid share the same dense retrieval. The graph lookups can
// run independently once the release snapshot has been pinned.
func (s server) recall(ctx context.Context, version int64, snapshot, query string, products []recommendedProduct, plan retrievalPlan, routes []recallRoute) {
	var wg sync.WaitGroup
	if plan.index {
		routes[0].Skipped = false
		routes[1].Skipped = false
		wg.Go(func() {
			start := time.Now()
			body, _ := json.Marshal(map[string]any{"release": version, "query": query, "topK": recallLimit})
			response, status := callRAG(ctx, ragHTTP, "/search", body)
			message := ""
			if status != http.StatusOK {
				message = fmt.Sprintf("本地索引检索失败（HTTP %d）", status)
			} else {
				message = s.indexRanks(ctx, version, snapshot, response, routes[:2])
			}
			if message != "" {
				for i := range 2 {
					routes[i].Message = message
					routes[i].MS = time.Since(start).Seconds() * 1000
					routes[i].ids = nil
				}
			}
		})
	}
	if plan.graph {
		routes[2].Skipped = false
		wg.Go(func() {
			start := time.Now()
			routes[2].ids, routes[2].Message = graphRanks(ctx, version, query, products)
			routes[2].MS = time.Since(start).Seconds() * 1000
		})
	}
	if plan.light {
		routes[3].Skipped = false
		wg.Go(func() {
			start := time.Now()
			result := s.compareLight(ctx, snapshot, query, recallLimit, version)
			routes[3].MS = time.Since(start).Seconds() * 1000
			routes[3].Message, _ = result["message"].(string)
			hits, _ := result["rows"].([]lightHit)
			for _, hit := range hits {
				routes[3].ids = append(routes[3].ids, hit.ID)
			}
		})
	}
	wg.Wait()
}

func (s server) indexRanks(ctx context.Context, version int64, snapshot string, response map[string]json.RawMessage, routes []recallRoute) string {
	var release int64
	var got string
	if json.Unmarshal(response["release"], &release) != nil || release != version || json.Unmarshal(response["snapshot"], &got) != nil || got != snapshot {
		return "正式版本或快照不匹配，已排除两路索引结果。"
	}
	expected, err := hitVersions(response, recallLimit)
	if err != nil {
		return "索引命中缺少有效的版本证据。"
	}
	_, hashes, err := readVersionDataset(ctx, s.db, slices.Collect(maps.Keys(expected)), version)
	var current map[string]string
	if err != nil || json.Unmarshal(hashes, &current) != nil || !maps.Equal(current, expected) {
		return "商品证据与正式版不一致，请重建本地索引。"
	}
	for i, key := range []string{"vector", "hybrid"} {
		var hits []struct{ Doc struct{ ID string } }
		if json.Unmarshal(response[key], &hits) != nil {
			return "索引排名无效。"
		}
		for _, h := range hits {
			routes[i].ids = append(routes[i].ids, h.Doc.ID)
		}
	}
	var extra float64
	if json.Unmarshal(response["vectorMs"], &routes[0].MS) != nil || json.Unmarshal(response["extraMs"], &extra) != nil {
		return "检索服务缺少耗时记录。"
	}
	routes[1].MS = routes[0].MS + extra
	return ""
}

func graphRanks(ctx context.Context, version int64, query string, products []recommendedProduct) ([]string, string) {
	q := normalizeQuestion(query)
	codes := []string{}
	for _, f := range recommendationFeatures {
		if strings.Contains(q, f.label) {
			codes = append(codes, f.code)
		}
	}
	route, model := graphRoute(q, codes)
	if sku := retailPattern.FindString(q); model == "" && sku != "" {
		for _, p := range products {
			if strings.EqualFold(p.SKU, sku) && p.Model != "" {
				route, model = "model", strings.ToLower(p.Model)
				break
			}
		}
	}
	if route == "skip" {
		return nil, "未识别到可查图谱的型号或能力。"
	}
	if route == "multiple" {
		return nil, "一次只能查询一个起始型号。"
	}
	rows, err := catalog.CapabilityPaths(ctx, version, "", catalog.GraphQuery{Route: route, Model: model, Codes: codes, Limit: len(products)}, func(string) {})
	if err != nil {
		return nil, "正式图谱路径查询失败。"
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		id, _ := row["id"].(string)
		ids = append(ids, id)
	}
	return ids, ""
}

// A product may occur in several lists, but only its first rank in each
// list counts. Keep SQL order as the deterministic tie breaker.
func (t *recommendationTrace) fuse(products []recommendedProduct) []recommendedProduct {
	byID := make(map[string]int, len(products))
	for i, p := range products {
		byID[p.ID] = i
	}
	for i := range t.Recall {
		route := &t.Recall[i]
		route.Count = 0 // Re-fusion after a supplement must not count the first round twice.
		if route.Message != "" {
			continue
		}
		if slices.ContainsFunc(route.ids, func(id string) bool { _, ok := byID[id]; return !ok }) {
			route.Message = "含所选版本以外的商品，已排除此路。"
			continue
		}
		for j, id := range route.ids {
			p := &products[byID[id]]
			if p.Ranks[i] != 0 {
				continue
			}
			p.Ranks[i] = j + 1
			p.RRF += 1 / float64(60+j+1)
			route.Count++
		}
	}
	pool := slices.DeleteFunc(products, func(p recommendedProduct) bool { return p.RRF == 0 })
	sort.SliceStable(pool, func(i, j int) bool { return pool[i].RRF > pool[j].RRF })
	for i := range pool {
		pool[i].FusionRank = i + 1
		t.Fusion = append(t.Fusion, fusionRow{fusionScore: pool[i].fusionScore, ID: pool[i].ID, Name: pool[i].Name})
	}
	return pool
}

func (r recallRoute) topIDs(k int) []string {
	var ids []string
	for _, id := range r.ids {
		if len(ids) >= k {
			break
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}
