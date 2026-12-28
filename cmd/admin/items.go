package main

import (
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/community"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
)

func bad(c *gin.Context, message string) { c.JSON(http.StatusBadRequest, gin.H{"error": message}) }

func (s server) items(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	kind, status := c.DefaultQuery("kind", "device"), c.Query("status")
	queue := c.Query("queue")
	onlyCommunity := c.Query("community")
	association := c.Query("association")
	if association != "" && (queue != "products" || (association != "auto" && association != "manual" && association != "none")) {
		bad(c, "无效的关联状态")
		return
	}
	validQueue := queue == "" || (kind == "device" && (queue == "products" || queue == "review" || queue == "ready" || queue == "missing"))
	validCommunity := onlyCommunity == "" || (onlyCommunity == "1" && (queue == "ready" || queue == "missing"))
	if !validQueue || !validCommunity || err != nil || page < 1 || page > 100000 || (kind != "device" && kind != "capability") || len(c.Query("q")) > 180 {
		bad(c, "无效的筛选条件")
		return
	}
	communityModels := []string{}
	if onlyCommunity == "1" {
		idx, err := community.LoadGateway3(community.DefaultGateway3Path)
		if err != nil {
			fail(c, err)
			return
		}
		seen := map[string]bool{}
		for _, e := range idx.Entries {
			for _, m := range e.Models {
				k := strings.ToLower(m)
				if !seen[k] {
					seen[k] = true
					communityModels = append(communityModels, k)
				}
			}
		}
	}
	s.query(c, `WITH counts AS (select batch_id,count(*) n from catalog.collection_items where item_kind='capability' group by 1),
 scoped AS (
 select i.batch_id batch,i.item_key key,i.item_kind kind,i.review_status status,i.captured_at captured,
 d.payload->>'model' model,d.payload->'version' version,split_part(d.item_key,':',4) category,
 b.payload as binding,coalesce(n,0) capabilities,CASE WHEN i.item_kind='capability' THEN i.payload END member
 from catalog.collection_items i
 join catalog.collection_items d on i.batch_id=d.batch_id and d.item_kind='device'
 left join catalog.collection_items b on b.batch_id=d.batch_id and b.item_key='cn/'||d.item_key
 and b.item_kind='binding' and b.review_status='approved'
 left join counts on i.batch_id=counts.batch_id
 where i.item_kind=$1 and (
 $6='' or ($6='products' and b.item_key is not null and d.review_status='approved')
 or ($6='review' and (b.item_key is not null or d.review_status in ('rejected','revoked')))
 or (b.item_key is null and (($6='ready' and n>0) or ($6='missing' and n is null))))
 union all
 select p.batch_id,p.item_key,p.item_kind,p.review_status,p.captured_at,
 a.payload->>'model',null::jsonb,p.payload->'Quote'->>'category',p.payload,0,null::jsonb
 from catalog.collection_items p left join catalog.collection_items a on a.batch_id=p.batch_id and a.item_kind='auto_model' and a.review_status='pending' where $6 in ('products','review') and `+unlinkedShop+`
 ), filtered as (
 select * from scoped where ($9='' or ($9='manual' and kind='device') or ($9='none' and kind='shop_product' and model is null) or ($9='auto' and kind='shop_product' and model is not null))
 and ($2='' or status=$2)
 and ($3='' or strpos(lower(concat_ws(' ',model,key,batch,member->>'type',binding->>'Brand',binding->>'Name',binding->>'SKU',binding->>'Protocols')),lower($3))>0)
 and ($4='' or category=$4)
 and (not $7::bool or lower(model)=any($8::text[])))
 select json_build_object('total',(select count(*) from filtered),
 'items',coalesce((select json_agg(t) from (select * from filtered order by capabilities desc,model,version desc,key,batch limit 15 offset $5)t),'[]'),
 'categories',(select json_agg(distinct category order by category) from scoped))`,
		kind, status, c.Query("q"), c.Query("category"), (page-1)*15, queue, onlyCommunity == "1", communityModels, association)
}

func (s server) detail(c *gin.Context) {
	hints, err := catalog.TechnicalHints(c.Request.Context(), s.db, c.Param("batch"))
	if err != nil {
		fail(c, err)
		return
	}
	s.query(c, `select json_build_object('hints',$2::jsonb,'device',d,'binding',(select payload from catalog.collection_items where batch_id=d.batch_id and item_kind='binding' and review_status='approved'),'members',coalesce((
 select json_agg(i order by (payload->>'siid')::int,payload->>'memberKind',(payload->>'iid')::int)
 from catalog.collection_items i where batch_id=d.batch_id and item_kind='capability'),'[]'),
 'history',coalesce((select json_agg(json_build_object('captured',p.captured_at,'status',p.review_status,'batch',p.batch_id,'payload',p.payload) order by p.captured_at desc)
 from catalog.collection_items p where p.item_key=d.item_key and p.batch_id<>d.batch_id and p.item_kind='device'),'[]'))
 from catalog.collection_items d where batch_id=$1 and item_kind='device'`, c.Param("batch"), hints)
}
