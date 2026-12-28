package main

import (
	"encoding/json"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
)

func (s server) setModel(c *gin.Context) {
	var r struct {
		GoodsID            int64
		Model, Batch, Next string
	}
	if c.ShouldBindJSON(&r) != nil {
		bad(c, "请选择技术型号")
		return
	}
	reviewResult(c, catalog.SetModel(c.Request.Context(), s.db, r.GoodsID, r.Model, r.Batch, r.Next), 1)
}

func (s server) models(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if len(q) > 180 {
		bad(c, "型号过长")
		return
	}
	s.query(c, `select coalesce(json_agg(m),'[]') from (
 select distinct payload->>'model' m from catalog.collection_items
 where item_kind='device' and review_status in ('approved','pending')
 and strpos(lower(payload->>'model'),lower($1))>0 order by m limit 80) t`, q)
}

func (s server) directory(c *gin.Context) {
	s.query(c, `with goods as (
 select p.batch_id batch,coalesce(b.batch_id,p.batch_id) evidence,p.review_status status,
 p.payload->'Quote' as quote,coalesce(b.payload,p.payload)-'Quote' as binding,
 coalesce((price.payload->>'PriceFen')::bigint,(p.payload->>'PriceFen')::bigint) price,
 case when latest.review_status='pending' then latest.review_note end anomaly,
 p.captured_at captured
 from catalog.collection_items p
 left join catalog.collection_items l on l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved'
 left join catalog.collection_items b on b.batch_id=l.payload->>'Batch' and b.item_kind='binding' and b.review_status='approved'
 left join lateral (select payload from catalog.collection_items q where q.batch_id=p.batch_id and q.item_kind='price_quote' and q.review_status='approved' order by captured_at desc,item_key desc limit 1) price on true
 left join lateral (select review_status,review_note from catalog.collection_items q where q.batch_id=p.batch_id and q.item_kind='price_quote' order by captured_at desc,item_key desc limit 1) latest on true
 where p.item_kind='shop_product' and p.review_status in ('pending','approved')
 union all
 select b.batch_id,b.batch_id,b.review_status,jsonb_build_object('name',b.payload->>'Name','category',split_part(d.item_key,':',4),'url',b.source_url,'model',d.payload->>'model'),b.payload,(b.payload->>'PriceFen')::bigint,null,b.captured_at
 from catalog.collection_items b join catalog.collection_items d on b.batch_id=d.batch_id and d.item_kind='device' and d.review_status='approved'
 where b.item_kind='binding' and b.review_status='approved' and not exists(select 1 from catalog.collection_items l where l.item_kind='shop_link' and l.review_status='approved' and l.payload->>'Batch'=b.batch_id)
 ) select coalesce(json_agg(goods order by captured desc,batch),'[]') from goods`)
}

func (s server) shopDetails(c *gin.Context) {
	batch := c.Param("batch")
	var digest string
	var id int64
	var history, models json.RawMessage
	err := s.db.QueryRow(c.Request.Context(), `select coalesce(p.payload->'Quote'->>'sha256',''),coalesce((p.payload->'Quote'->>'goodsId')::bigint,0),
 coalesce((select json_agg(json_build_object('at',h.captured_at,'kind',h.item_kind,'note',h.review_note,'change',case when h.item_kind='model_history' then h.payload end) order by h.captured_at desc)
 from catalog.collection_items h where h.batch_id=p.batch_id and h.item_kind in ('shop_product','model_history','shop_link','auto_model')),'[]'),
 coalesce((select json_agg(t order by t.version desc) from (
 select d.batch_id batch,d.payload->'version' version,
 coalesce((select json_agg(distinct split_part(x.payload->>'type',':',4)) from catalog.collection_items x where x.batch_id=d.batch_id and x.item_kind='capability' and x.review_status in ('pending','approved')),'[]') codes
 from catalog.collection_items d where d.item_kind='device' and d.review_status in ('pending','approved') and d.payload->>'model'=$2) t),'[]')
 from catalog.collection_items p where p.batch_id=$1 and p.item_kind in ('shop_product','binding')`, batch, c.Query("model")).Scan(&digest, &id, &history, &models)
	if err != nil {
		fail(c, err)
		return
	}
	result := gin.H{"history": history, "specs": models}
	if digest != "" {
		detail, e := mishop.ReadDetail(mishop.DefaultDir, digest)
		if e != nil || !detail.Goods[id] {
			result["warning"] = "原始详情缺失或校验失败"
		} else {
			result["pages"] = detail.Pages
		}
	}
	c.JSON(200, result)
}
