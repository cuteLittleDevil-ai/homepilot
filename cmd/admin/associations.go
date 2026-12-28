package main

import (
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

func (s server) associations(c *gin.Context) {
	s.query(c, `select coalesce(json_object_agg(batch_id,info),'{}') from (
 select a.batch_id,a.payload||jsonb_build_object('source',a.source_url,'automatic',not coalesce((a.payload->>'manual')::boolean,false)) info
 from catalog.collection_items a where a.item_kind='auto_model' and a.review_status='pending'
 and not exists(select 1 from catalog.collection_items l where l.batch_id=a.batch_id and l.item_kind='shop_link' and l.review_status='approved')
 union all
 select l.batch_id,jsonb_build_object('model',d.payload->>'model','batch',d.batch_id,'automatic',false)
 from catalog.collection_items l join catalog.collection_items d on d.batch_id=l.payload->>'Batch' and d.item_kind='device' and d.review_status='approved'
 where l.item_kind='shop_link' and l.review_status='approved') links`)
}

func (s server) unlink(c *gin.Context) {
	var req struct {
		GoodsID      int64
		Model, Batch string
	}
	if c.ShouldBindJSON(&req) != nil {
		bad(c, "商品关联参数无效")
		return
	}
	reviewResult(c, catalog.Unlink(c.Request.Context(), s.db, req.GoodsID, req.Model, req.Batch), 1)
}
