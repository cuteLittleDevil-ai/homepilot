package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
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
	cmd := exec.CommandContext(ctx, ".venv/bin/python", "-B", "rag/compare.py")
	cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TOKENIZERS_PARALLELISM=false")
	cmd.Stdin = bytes.NewReader(input)
	procStart := time.Now()
	result, err := cmd.Output()
	procTime := time.Since(procStart)
	if ctx.Err() != nil {
		c.JSON(504, gin.H{"error": "本地检索超时，请缩小数据集或检查模型环境"})
		return
	}
	var response map[string]json.RawMessage
	if err != nil || json.Unmarshal(result, &response) != nil || response["stages"] == nil {
		c.JSON(503, gin.H{"error": "本地检索失败，请检查 Python 依赖和 BGE 模型，并确认 Docker 中的 Qdrant 已启动（127.0.0.1:6333）"})
		return
	}
	// Child stages are nested in the process time. Keep the residual separate:
	// interpreter startup, stdin/stdout transfer and process teardown.
	response["timing"], _ = json.Marshal(gin.H{
		"sqlMs":     sqlTime.Seconds() * 1000,
		"processMs": procTime.Seconds() * 1000,
		"serverMs":  time.Since(started).Seconds() * 1000,
	})
	c.JSON(200, response)
}
