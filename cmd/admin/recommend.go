package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

// Only the thumbnail comes from collection data. Match the exact published
// shop URL (including the selected goods ID), never a similar product name.
const releaseProducts = `select d.variant_id,d.display_name,d.model_id,coalesce(d.retail_model,''),
 e.url,p.amount_fen,coalesce((select c.payload->'Quote'->>'imageUrl' from catalog.collection_items c
 where c.item_kind='shop_product' and c.source_url=e.url
 order by (c.batch_id=d.variant_id) desc,c.captured_at desc limit 1),'')
 from catalog.devices d join catalog.catalog_versions v using(release_id)
 join catalog.evidence e using(release_id,evidence_id)
 left join catalog.device_prices p on p.release_id=d.release_id and p.variant_id=d.variant_id and p.is_reference
 where d.release_id=$1 and v.graph_status='ready' order by d.variant_id`

type recommendedProduct struct {
	fusionScore
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Model      string   `json:"model"`
	SKU        string   `json:"sku"`
	URL        string   `json:"url"`
	Price      *int64   `json:"priceFen"`
	Image      string   `json:"image"`
	Features   []string `json:"features"`
	Similarity float64  `json:"similarity"`
	Score      float64  `json:"score"`
}

type stepRecall struct {
	Name    string   `json:"name"`
	Count   int      `json:"count"`
	MS      float64  `json:"ms"`
	Message string   `json:"message,omitempty"`
	IDs     []string `json:"ids,omitempty"`
}

type recommendationStep struct {
	Routes  []stepRecall `json:"routes,omitempty"`
	Filters []filterStep `json:"filters,omitempty"`
	Name    string       `json:"name"`
	MS      float64      `json:"ms"`
	Detail  string       `json:"detail"`
	Failed  bool         `json:"failed,omitempty"`
}

type filterStep struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Before int    `json:"before"`
	After  int    `json:"after"`
}

type recommendationTrace struct {
	Routing    *routingDecision     `json:"routing,omitempty"`
	Recall     []recallRoute        `json:"recall,omitempty"`
	Fusion     []fusionRow          `json:"fusion,omitempty"`
	Snapshot   string               `json:"snapshot,omitempty"`
	Steps      []recommendationStep `json:"steps"`
	Filters    []filterStep         `json:"filters"`
	Candidates int                  `json:"candidates"`
	MinScore   float64              `json:"minScore"`
	ServerMS   float64              `json:"serverMs"`
	since      time.Time
}

func (t *recommendationTrace) step(name, detail string) {
	now := time.Now()
	t.Steps = append(t.Steps, recommendationStep{Name: name, Detail: detail, MS: now.Sub(t.since).Seconds() * 1000})
	t.since = now
	if t.Routing != nil && name == "条件筛选" {
		t.Steps[len(t.Steps)-1].Filters = t.Filters
	}
}

// Snapshot only sources called in this round. The fusion pool includes prior rounds too.
func (t *recommendationTrace) recordRound(plan retrievalPlan) {
	step := &t.Steps[len(t.Steps)-1]
	for i, active := range [...]bool{plan.index, plan.index, plan.graph, plan.light} {
		if !active {
			continue
		}
		route := t.Recall[i]
		entry := stepRecall{Name: route.Name, Count: route.Count, MS: route.MS, Message: route.Message}
		if route.Message == "" {
			for _, id := range route.ids {
				if !slices.Contains(entry.IDs, id) {
					entry.IDs = append(entry.IDs, id)
				}
				if len(entry.IDs) == 6 {
					break
				}
			}
		}
		step.Routes = append(step.Routes, entry)
	}
}

type recommendationRequest struct {
	Adaptive bool
	Version  int64
	Query    string
}
type recommendationAnswer struct {
	Version int64                `json:"version"`
	Trace   recommendationTrace  `json:"trace"`
	Items   []recommendedProduct `json:"items"`
	Error   string               `json:"error,omitempty"`
}

func (s server) recommend(c *gin.Context) {
	var req recommendationRequest
	if c.ShouldBindJSON(&req) != nil || req.Version <= 0 || strings.TrimSpace(req.Query) == "" || utf8.RuneCountInString(req.Query) > 200 {
		bad(c, "请选择正式版本并输入 1 至 200 字的问题")
		return
	}
	status, result := s.runRecommendation(c.Request.Context(), req)
	c.JSON(status, result)
}

func (s server) runRecommendation(parent context.Context, req recommendationRequest) (int, recommendationAnswer) {
	start := time.Now()
	trace := recommendationTrace{since: start, Filters: []filterStep{}}
	stop := func(status int, name, message string) (int, recommendationAnswer) {
		trace.step(name, message)
		trace.Steps[len(trace.Steps)-1].Failed = true
		trace.ServerMS = time.Since(start).Seconds() * 1000
		return status, recommendationAnswer{Version: req.Version, Trace: trace, Error: message}
	}
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, releaseProducts, req.Version)
	if err != nil {
		return stop(500, "PostgreSQL", "无法读取商品资料。")
	}
	defer rows.Close()
	var products []recommendedProduct
	for rows.Next() {
		var p recommendedProduct
		if err := rows.Scan(&p.ID, &p.Name, &p.Model, &p.SKU, &p.URL, &p.Price, &p.Image); err != nil {
			return stop(500, "PostgreSQL", "无法读取商品资料。")
		}
		if strings.HasPrefix(p.Model, "mi-shop:") {
			p.Model = ""
		}
		products = append(products, p)
	}
	if rows.Err() != nil {
		return stop(500, "PostgreSQL", "商品资料读取中断。")
	}
	if len(products) == 0 {
		return stop(409, "PostgreSQL", "版本不存在或图谱尚未同步")
	}
	trace.step("PostgreSQL", fmt.Sprintf("读取 V%d 的 %d 款商品、参考价和图片地址", req.Version, len(products)))
	members, err := catalog.ReleaseMembers(ctx, req.Version)
	if err != nil {
		return stop(503, "Neo4j", "无法读取该版本的 Neo4j 图谱，请检查连接后重试。")
	}
	withMembers := 0
	for _, p := range products {
		if len(members[p.ID]) > 0 {
			withMembers++
		}
		if _, ok := members[p.ID]; !ok {
			return stop(409, "Neo4j", "正式图谱缺少商品，请重新同步该版本。")
		}
	}
	trace.step("Neo4j", fmt.Sprintf("核对 %d 款商品，%d 款有能力声明", len(products), withMembers))
	query := strings.ToLower(strings.TrimSpace(req.Query))
	select {
	case ragSlot <- struct{}{}:
		defer func() { <-ragSlot }()
	default:
		return stop(429, "检索", "本地检索服务忙，请稍后重试。")
	}
	snapshot, err := indexSnapshot(ctx, req.Version)
	if err != nil {
		return stop(503, "正式索引", "无法读取正式索引，请检查本地检索服务。")
	}
	if !lightSnapshot.MatchString(snapshot) {
		return stop(409, "正式索引", "该版本尚无本地索引，请在发布管理中构建。")
	}
	trace.Snapshot = snapshot
	trace.step("正式索引", fmt.Sprintf("锁定 V%d 快照 %s", req.Version, snapshot[:10]))
	plan := retrievalPlan{index: true, graph: true, light: true}
	trace.Recall = []recallRoute{{Name: "Vector", Skipped: true}, {Name: "Hybrid", Skipped: true}, {Name: "KG-RAG", Skipped: true}, {Name: "LightRAG", Skipped: true}}
	if req.Adaptive {
		plan = planRetrieval(query)
		trace.Routing = &routingDecision{Checks: plan.checks, Reason: plan.reason, Routes: plan.sources()}
		trace.step("查询路由", plan.reason+" · "+strings.Join(trace.Routing.Routes, " / "))
		trace.Routing.MS = trace.Steps[len(trace.Steps)-1].MS
		if !plan.index && !plan.graph && !plan.light {
			items := trace.filterProducts(query, products, members)
			trace.Candidates = len(items)
			trace.Routing.Review = fmt.Sprintf("正式目录筛选后剩余 %d 款", len(items))
			trace.Routing.LightStatus = "跳过"
			trace.Routing.LightDetail = "型号限定了查询范围，仅核对目录和能力。"
			trace.step("条件筛选", fmt.Sprintf("正式目录 %d 款 → %d 款，按型号直接匹配，最多返回 3 款", len(products), len(items)))
			trace.ServerMS = time.Since(start).Seconds() * 1000
			return 200, recommendationAnswer{Version: req.Version, Trace: trace, Items: items[:min(3, len(items))]}
		}
	}
	var items []recommendedProduct
	for {
		s.recall(ctx, req.Version, snapshot, query, products, plan, trace.Recall)
		trace.step("并行召回", strings.Join(plan.sources(), " / "))
		trace.Fusion = nil
		trace.Filters = []filterStep{}
		trace.MinScore = 0
		pool := trace.fuse(slices.Clone(products))
		if req.Adaptive {
			trace.recordRound(plan)
		}
		if req.Adaptive && plan.light {
			trace.Routing.recordLight(trace.Recall[3])
			if trace.Routing.Fallback == "" {
				trace.Routing.Review = fmt.Sprintf("首轮联合检索，去重后 %d 款", len(pool))
			}
		}
		failed := !slices.ContainsFunc(trace.Recall, func(r recallRoute) bool { return !r.Skipped && r.Message == "" })
		trace.step("RRF 融合", fmt.Sprintf("按商品 ID 去重，得到 %d 款", len(pool)))
		items = trace.filterProducts(query, pool, members)
		for _, p := range items {
			trace.Fusion[p.FusionRank-1].Eligible = true
		}
		trace.Candidates = len(items)
		trace.step("条件筛选", fmt.Sprintf("%d 款 → %d 款", len(pool), len(items)))
		// Rank once, after all necessary graph and index results have been merged.
		if len(items) > 0 && !(req.Adaptive && plan.graph && !plan.light && len(items) > 3) {
			texts := []string{query}
			for _, p := range items {
				texts = append(texts, p.Name+" "+p.SKU+" "+p.Model+" "+strings.Join(p.Features, " "))
			}
			scores, err := trace.similarities(ctx, texts)
			if err != nil {
				return stop(503, "BGE · /embed", "本地 BGE 检索服务暂不可用，请稍后重试。")
			}
			items = trace.rankProducts(items, scores)
			trace.step("相关性排序", fmt.Sprintf("%d 款候选，返回 %d 款", trace.Candidates, len(items)))
		}
		if req.Adaptive && trace.Routing.Fallback == "" && !plan.light {
			eligible := 0
			if plan.graph || len(items) == 0 {
				var check recommendationTrace
				eligible = len(check.filterProducts(query, products, members))
			}
			extra, reason := plan.supplement(failed, len(items), eligible)
			trace.Routing.recordCheck(plan, extra, failed, len(items), eligible)
			if reason != "" {
				trace.Routing.Fallback = reason
				trace.Routing.Routes = append(trace.Routing.Routes, extra.sources()...)
				trace.step("补充检索", reason+"，合并后重新筛选")
				plan = extra
				continue
			}
		}
		if failed {
			return stop(503, "融合排名", "没有可用的召回结果，请检查各路状态。")
		}
		break
	}
	trace.ServerMS = time.Since(start).Seconds() * 1000
	return 200, recommendationAnswer{Version: req.Version, Trace: trace, Items: items}
}

var recommendationFeatures = []struct{ code, label string }{
	{"double-click", "双击"}, {"long-press", "长按"}, {"click", "单击"}, {"occupancy-status", "人体存在"},
	{"motion-detected", "人体移动"}, {"illumination", "光照强度"}, {"electric-power", "实时功率"},
	{"power-consumption", "用电量"}, {"color-temperature", "色温"}, {"brightness", "亮度"},
	{"relative-humidity", "相对湿度"}, {"target-humidity", "目标湿度"}, {"target-temperature", "目标温度"},
}

var budgetPattern = regexp.MustCompile(`(?:预算|不超过|最多|上限|低于|小于)\s*[为是约在￥¥]?\s*([0-9]+(?:\.[0-9]{1,2})?)|([0-9]+(?:\.[0-9]{1,2})?)\s*[元块]?\s*(?:以内|以下|之内|封顶)`)
var retailPattern = regexp.MustCompile(`\b[a-z]{2,}[a-z0-9]*[0-9][a-z0-9-]{2,}\b`)
var productType = regexp.MustCompile(`开关|插座|吸顶灯|台灯|夜灯|灯具|冰箱|电饭煲|洗衣机|扫拖机器人|门锁|窗帘|加湿器|空气净化器|净水器|空调|温湿度计|摄像机|传感器|网关`)

func normalizeQuestion(q string) string {
	return strings.NewReplacer("双按", "双击", "双击开灯", "双击", "有没有人", "人体存在", "是否有人", "人体存在", "有人经过", "人体移动", "人体感应", "人体移动", "耗电量", "用电量", "调光", "亮度").Replace(q)
}

func (t *recommendationTrace) filterProducts(q string, products []recommendedProduct, members map[string][]string) []recommendedProduct {
	q = normalizeQuestion(q)
	items := append([]recommendedProduct{}, products...)
	// Record the actual elimination order. A product matching several explicit
	// model, category or capability constraints still receives only one bonus.
	apply := func(label, value string, match func(recommendedProduct) bool) {
		before := len(items)
		items = slices.DeleteFunc(items, func(p recommendedProduct) bool { return !match(p) })
		t.Filters = append(t.Filters, filterStep{label, value, before, len(items)})
	}
	if m := budgetPattern.FindStringSubmatch(q); m != nil {
		n, err := strconv.ParseFloat(m[1]+m[2], 64)
		if err != nil || n > 1e9 {
			apply("预算", "超出可用范围", func(recommendedProduct) bool { return false })
			return items
		}
		limit := int64(n*100 + 0.5)
		if strings.HasPrefix(m[0], "低于") || strings.HasPrefix(m[0], "小于") {
			limit--
		}
		apply("预算", m[0], func(p recommendedProduct) bool { return p.Price != nil && *p.Price <= limit })
	}
	model := miotModel.FindString(q)
	sku := retailPattern.FindString(q)
	kind := productType.FindString(q)
	if model != "" {
		apply("技术型号", model, func(p recommendedProduct) bool { return strings.EqualFold(model, p.Model) })
	} else if sku != "" {
		apply("零售型号", strings.ToUpper(sku), func(p recommendedProduct) bool { return strings.EqualFold(sku, p.SKU) })
	}
	if kind != "" {
		apply("品名包含", strings.TrimSuffix(kind, "具"), func(p recommendedProduct) bool { return strings.Contains(p.Name, strings.TrimSuffix(kind, "具")) })
	}
	var required []string
	for _, f := range recommendationFeatures {
		if strings.Contains(q, f.label) {
			apply("图谱声明", f.label, func(p recommendedProduct) bool { return slices.Contains(members[p.ID], f.code) })
			required = append(required, f.label)
		}
	}
	for i := range items {
		p := &items[i]
		if model != "" || sku != "" || kind != "" || len(required) > 0 {
			p.Score = 1
		}
		p.Features = slices.Clone(required)
		for _, f := range recommendationFeatures {
			if len(p.Features) < 4 && slices.Contains(members[p.ID], f.code) && !slices.Contains(p.Features, f.label) {
				p.Features = append(p.Features, f.label)
			}
		}
	}
	return items
}

func (t *recommendationTrace) rankProducts(items []recommendedProduct, scores []float64) []recommendedProduct {
	for i := range items {
		items[i].Similarity = scores[i]
		items[i].Score += scores[i] + items[i].RRF
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Score > items[j].Score })
	// Avoid filling a short answer with unrelated semantic matches.
	if len(items) == 0 {
		return items
	}
	t.MinScore = max(0.48, items[0].Score-0.13)
	n := 0
	for n < len(items) && n < 3 && items[n].Score >= t.MinScore {
		n++
	}
	return items[:n]
}

// BGE returns unit-length vectors. Only encode this release's candidates,
// without reading or replacing the collection index.
func (t *recommendationTrace) similarities(ctx context.Context, texts []string) ([]float64, error) {
	var query []float64
	var scores []float64
	for start := 0; start < len(texts); start += 32 {
		batch := texts[start:min(start+32, len(texts))]
		body, _ := json.Marshal(gin.H{"texts": batch})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ragURL+"/embed", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-HomePilot", "admin")
		resp, err := ragHTTP.Do(req)
		if err != nil {
			return nil, err
		}
		var out struct{ Vectors [][]float64 }
		err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(out.Vectors) != len(batch) {
			return nil, errors.New("invalid embedding response")
		}
		for _, v := range out.Vectors {
			if len(v) == 0 || query != nil && len(v) != len(query) {
				return nil, errors.New("invalid embedding dimension")
			}
			if query == nil {
				query = v
				continue
			}
			var score float64
			for i, x := range v {
				score += query[i] * x
			}
			scores = append(scores, score)
		}
		t.step("BGE · /embed", fmt.Sprintf("第 %d 批，%d 段文本，%d 维向量", start/32+1, len(batch), len(query)))
	}
	return scores, nil
}
