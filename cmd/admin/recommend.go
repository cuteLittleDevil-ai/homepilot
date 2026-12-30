package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Model    string   `json:"model"`
	SKU      string   `json:"sku"`
	URL      string   `json:"url"`
	Price    *int64   `json:"priceFen"`
	Image    string   `json:"image"`
	Features []string `json:"features"`
	score    float64
}

func (s server) recommend(c *gin.Context) {
	var req struct {
		Version int64
		Query   string
	}
	if c.ShouldBindJSON(&req) != nil || req.Version <= 0 || strings.TrimSpace(req.Query) == "" || utf8.RuneCountInString(req.Query) > 200 {
		bad(c, "请选择正式版本并输入 1 至 200 字的问题")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, releaseProducts, req.Version)
	if err != nil {
		fail(c, err)
		return
	}
	defer rows.Close()
	var products []recommendedProduct
	for rows.Next() {
		var p recommendedProduct
		if err := rows.Scan(&p.ID, &p.Name, &p.Model, &p.SKU, &p.URL, &p.Price, &p.Image); err != nil {
			fail(c, err)
			return
		}
		if strings.HasPrefix(p.Model, "mi-shop:") {
			p.Model = ""
		}
		products = append(products, p)
	}
	if rows.Err() != nil {
		fail(c, rows.Err())
		return
	}
	if len(products) == 0 {
		c.JSON(409, gin.H{"error": "版本不存在或图谱尚未同步"})
		return
	}
	members, err := catalog.ReleaseMembers(ctx, req.Version)
	if err != nil {
		c.JSON(503, gin.H{"error": "无法读取该版本的 Neo4j 图谱，请检查连接后重试。"})
		return
	}
	for _, p := range products {
		if _, ok := members[p.ID]; !ok {
			c.JSON(409, gin.H{"error": "正式图谱缺少商品，请重新同步该版本。"})
			return
		}
	}
	query := strings.ToLower(strings.TrimSpace(req.Query))
	items := filterProducts(query, products, members)
	if len(items) > 0 {
		texts := []string{query}
		for _, p := range items {
			texts = append(texts, p.Name+" "+p.SKU+" "+p.Model+" "+strings.Join(p.Features, " "))
		}
		scores, err := similarities(ctx, texts)
		if err != nil {
			c.JSON(503, gin.H{"error": "本地 BGE 检索服务暂不可用，请稍后重试。"})
			return
		}
		items = rankProducts(items, scores)
	}
	c.JSON(200, gin.H{"version": req.Version, "items": items})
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

func filterProducts(q string, products []recommendedProduct, members map[string][]string) []recommendedProduct {
	q = strings.NewReplacer("双按", "双击", "双击开灯", "双击", "有没有人", "人体存在", "是否有人", "人体存在", "有人经过", "人体移动", "人体感应", "人体移动", "耗电量", "用电量", "调光", "亮度").Replace(q)
	items := []recommendedProduct{}
	var limit int64 = -1
	if m := budgetPattern.FindStringSubmatch(q); m != nil {
		n, err := strconv.ParseFloat(m[1]+m[2], 64)
		if err != nil || n > 1e9 {
			return items
		}
		limit = int64(n*100 + 0.5)
		if strings.HasPrefix(m[0], "低于") || strings.HasPrefix(m[0], "小于") {
			limit--
			if limit < 0 {
				return items
			}
		}
	}
	model := miotModel.FindString(q)
	sku := retailPattern.FindString(q)
	kind := productType.FindString(q)
	for _, p := range products {
		if limit >= 0 && (p.Price == nil || *p.Price > limit) {
			continue
		}
		if model != "" && !strings.EqualFold(model, p.Model) || model == "" && sku != "" && !strings.EqualFold(sku, p.SKU) {
			continue
		}
		if kind != "" && !strings.Contains(p.Name, strings.TrimSuffix(kind, "具")) {
			continue
		}
		if model != "" || sku != "" || kind != "" {
			p.score = 1
		}
		missing := false
		for _, f := range recommendationFeatures {
			has := slices.Contains(members[p.ID], f.code)
			if strings.Contains(q, f.label) {
				if !has {
					missing = true
					break
				}
				p.score = 1
				p.Features = append(p.Features, f.label)
			}
		}
		if missing {
			continue
		}
		for _, f := range recommendationFeatures {
			if len(p.Features) < 4 && slices.Contains(members[p.ID], f.code) && !slices.Contains(p.Features, f.label) {
				p.Features = append(p.Features, f.label)
			}
		}
		items = append(items, p)
	}
	return items
}

func rankProducts(items []recommendedProduct, scores []float64) []recommendedProduct {
	for i := range items {
		items[i].score += scores[i]
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
	// Avoid filling a short answer with unrelated semantic matches.
	n := 0
	for n < len(items) && n < 3 && items[n].score >= 0.48 && items[n].score >= items[0].score-0.13 {
		n++
	}
	return items[:n]
}

// BGE returns unit-length vectors. Only encode this release's candidates,
// without reading or replacing the collection index.
func similarities(ctx context.Context, texts []string) ([]float64, error) {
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
	}
	return scores, nil
}
