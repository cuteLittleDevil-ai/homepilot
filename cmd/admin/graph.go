package main

import (
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
	"strconv"
)

func (s server) graph(c *gin.Context) {
	version, err := strconv.ParseInt(c.Query("version"), 10, 64)
	if err != nil || version < 0 {
		bad(c, "无效版本")
		return
	}
	id := c.Query("id")
	if version == 0 {
		if id == "" {
			s.query(c, `select coalesce(json_agg(t order by model,version desc,id),'[]') from (
   select batch_id id,payload->>'model' model,payload->'version' version from catalog.collection_items
   where item_kind='device' and review_status in ('approved','pending') and batch_id in
    (select batch_id from catalog.collection_items where item_kind='capability' and review_status in ('approved','pending')))t`)
		} else {
			s.query(c, `select json_build_object('model',d.payload->>'model','spec',d.item_key,
   'members',json_agg(json_build_object('kind',m.payload->>'memberKind','siid',m.payload->'siid','iid',m.payload->'iid',
   'code',split_part(m.payload->>'service',':',4)||'.'||(m.payload->>'memberKind')||'.'||split_part(m.payload->>'type',':',4),
   'access',m.payload->'access','url',m.source_url,'status',m.review_status) order by (m.payload->>'siid')::int,(m.payload->>'iid')::int,m.item_key))
   from catalog.collection_items d join catalog.collection_items m using(batch_id)
   where d.batch_id=$1 and d.item_kind='device' and m.item_kind='capability'
   and d.review_status in ('approved','pending') and m.review_status in ('approved','pending')
   group by d.item_key,d.payload`, id)
		}
		return
	}
	ctx := c.Request.Context()
	var ready bool
	if err = s.db.QueryRow(ctx, "select graph_status='ready' from catalog.catalog_versions where release_id=$1", version).Scan(&ready); err != nil {
		fail(c, err)
		return
	}
	if !ready {
		c.JSON(409, gin.H{"error": "该版本图谱尚未就绪"})
		return
	}
	if id == "" {
		s.query(c, `select coalesce(json_agg(json_build_object('id',variant_id,'model',model_id,'name',display_name,'sku',retail_model) order by model_id,variant_id),'[]') from catalog.devices where release_id=$1`, version)
		return
	}
	graph, err := catalog.ReadGraph(ctx, version, id)
	if err != nil {
		fail(c, err)
		return
	}
	if graph == nil {
		c.JSON(404, gin.H{"error": "当前版本未找到该设备的图谱"})
		return
	}
	c.JSON(200, graph)
}
