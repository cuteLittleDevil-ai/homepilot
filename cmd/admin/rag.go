package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// One SELECT gives both retrievers the same snapshot, including the approved
// binding even when a device has no eligible capability declarations.
const ragDataset = `with products as (
 select p.batch_id, p.payload->>'Name' as name, p.payload->>'SKU' as sku,
 p.payload->'Quote'->>'goodsId' as model, p.source_url, false as technical
 from catalog.collection_items p where ` + unlinkedShop + ` and p.payload->>'Confirmed'='true'
 union all
 select b.batch_id,b.payload->>'Name',b.payload->>'SKU',d.payload->>'model',b.source_url,true
 from catalog.collection_items b join catalog.collection_items d using(batch_id)
 where b.item_kind='binding' and b.review_status='approved' and b.payload->>'Confirmed'='true'
 and d.item_kind='device' and d.review_status='approved' and b.item_key='cn/'||d.item_key
)
select coalesce(json_agg(json_build_object(
 'id',p.batch_id,'name',p.name,'sku',p.sku,'model',p.model,'url',p.source_url,
 'members',coalesce((select json_agg(json_build_object(
 'key',c.item_key,'code',split_part(c.payload->>'type',':',4),
 'service',split_part(c.payload->>'service',':',4),'kind',c.payload->>'memberKind',
 'url',c.source_url) order by c.item_key)
 from catalog.collection_items c where p.technical and c.batch_id=p.batch_id
 and c.item_kind='capability' and c.review_status='approved' and c.payload->>'kind'='DECLARES'),'[]')
) order by p.batch_id),'[]') from products p`

const ragURL = "http://127.0.0.1:8000"

var ragHTTP = &http.Client{
	Timeout:       55 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func logRAGStartup() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ragURL+"/status", nil)
	resp, err := ragHTTP.Do(req)
	if err != nil {
		slog.Warn("BGE 尚未就绪，检索暂不可用", "service", ragURL)
		return
	}
	defer resp.Body.Close()
	var status struct {
		Model                                   string
		BGEDeltaMB, WeightsMB, RSSMB, StartupMs float64
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&status) != nil || status.Model == "" {
		slog.Warn("无法读取 BGE 启动信息", "status", resp.StatusCode)
		return
	}
	slog.Info("BGE 模型已就绪", "model", status.Model, "load_and_warmup_rss_delta_MB", status.BGEDeltaMB,
		"weights_MB", status.WeightsMB, "process_rss_MB", status.RSSMB, "startup_ms", status.StartupMs)
}

func searchRAG(ctx context.Context, client *http.Client, input []byte) (map[string]json.RawMessage, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ragURL+"/search", bytes.NewReader(input))
	if err != nil {
		return nil, http.StatusInternalServerError
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HomePilot", "admin")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			return nil, http.StatusGatewayTimeout
		}
		slog.Warn("检索服务不可用", "errorType", fmt.Sprintf("%T", err))
		return nil, http.StatusServiceUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, resp.StatusCode
	}
	var result map[string]json.RawMessage
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&result) != nil || result["stages"] == nil || result["startup"] == nil {
		slog.Error("检索服务响应异常", "status", resp.StatusCode)
		return nil, http.StatusBadGateway
	}
	return result, http.StatusOK
}

var ragSlot = make(chan struct{}, 1)

func (s server) compareRAG(c *gin.Context) {
	started := time.Now()
	var req struct {
		Query    string          `json:"query"`
		TopK     int             `json:"topK"`
		Products json.RawMessage `json:"products"`
	}
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Query) == "" || utf8.RuneCountInString(req.Query) > 200 || req.TopK < 1 || req.TopK > 10 {
		c.JSON(400, gin.H{"error": "请输入 1 至 200 字的问题，Top K 范围为 1 至 10"})
		return
	}
	select {
	case ragSlot <- struct{}{}:
		defer func() { <-ragSlot }()
	default:
		c.JSON(429, gin.H{"error": "本地模型正在检索，请稍后重试"})
		return
	}
	ctx := c.Request.Context()
	sqlStart := time.Now()
	if err := s.db.QueryRow(ctx, ragDataset).Scan(&req.Products); err != nil {
		fail(c, err)
		return
	}
	sqlTime := time.Since(sqlStart)
	if string(req.Products) == "[]" {
		c.JSON(422, gin.H{"error": "暂无已审核且已确认的商品，请先完成商品审核"})
		return
	}
	req.Query = strings.TrimSpace(req.Query)
	input, err := json.Marshal(req)
	if err != nil {
		fail(c, err)
		return
	}
	searchStart := time.Now()
	response, status := searchRAG(ctx, ragHTTP, input)
	searchTime := time.Since(searchStart)
	if status != http.StatusOK {
		message := "检索服务不可用，请检查 Docker 中的 rag 和 qdrant 服务"
		switch status {
		case http.StatusTooManyRequests:
			message = "本地模型正在检索，请稍后重试"
		case http.StatusGatewayTimeout:
			message = "检索超时，请稍后重试"
		}
		c.JSON(status, gin.H{"error": message})
		return
	}
	response["timing"], _ = json.Marshal(gin.H{
		"sqlMs":     sqlTime.Seconds() * 1000,
		"serviceMs": searchTime.Seconds() * 1000,
		"serverMs":  time.Since(started).Seconds() * 1000,
	})
	c.JSON(200, response)
}
