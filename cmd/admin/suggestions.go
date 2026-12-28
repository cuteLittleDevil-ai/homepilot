package main

import (
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/community"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
)

type suggestion struct {
	Hints    []community.Hint `json:"hints,omitempty"`
	Leads    []string         `json:"leads,omitempty"`
	Conflict string           `json:"conflict,omitempty"`
	Warning  string           `json:"warning,omitempty"`
	Shared   bool             `json:"shared,omitempty"`
	Reasons  []string         `json:"reasons,omitempty"`
}

func (s server) suggestions(c *gin.Context) {
	idx, err := community.LoadGateway3(community.DefaultGateway3Path)
	if err != nil {
		fail(c, err)
		return
	}
	ctx := c.Request.Context()
	target := c.Query("batch")
	if len(target) > 180 {
		bad(c, "无效规格批次")
		return
	}
	var selected string
	var channels int
	if target != "" {
		err = s.db.QueryRow(ctx, `select d.payload->>'model',count(distinct c.payload->>'siid') filter(where split_part(c.payload->>'service',':',4)='switch')
 from catalog.collection_items d left join catalog.collection_items c on c.batch_id=d.batch_id and c.item_kind='capability'
 where d.item_kind='device' and d.batch_id=$1 group by d.payload->>'model'`, target).Scan(&selected, &channels)
		if err != nil {
			fail(c, err)
			return
		}
	}
	names, err := community.LoadNames(community.NamesPath)
	if err != nil {
		fail(c, err)
		return
	}
	rows, err := s.db.Query(ctx, `select coalesce(b.batch_id,p.batch_id),p.payload->>'Name',
 coalesce(b.payload->>'SKU',p.payload->>'SKU',''),coalesce(d.payload->>'model',a.payload->>'model',''),
 coalesce(p.payload->'Quote'->>'sha256',''),coalesce((p.payload->'Quote'->>'goodsId')::bigint,0)
 from catalog.collection_items p
 left join catalog.collection_items l on l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved'
 left join catalog.collection_items b on b.batch_id=l.payload->>'Batch' and b.item_kind='binding' and b.review_status='approved' and b.source_url=p.source_url
 left join catalog.collection_items d on d.batch_id=b.batch_id and d.item_kind='device' and d.review_status='approved'
 left join catalog.collection_items a on a.batch_id=p.batch_id and a.item_kind='auto_model' and a.review_status='pending'
 where p.item_kind='shop_product' and p.review_status in ('approved','pending') and ($1::boolean or l.batch_id is null)`, target == "")
	if err != nil {
		fail(c, err)
		return
	}
	defer rows.Close()
	out := map[string]suggestion{}
	cache := map[string]mishop.Detail{}
	for rows.Next() {
		var batch, name, sku, model, digest string
		var id int64
		if err = rows.Scan(&batch, &name, &sku, &model, &digest, &id); err != nil {
			fail(c, err)
			return
		}
		detail, ok := cache[digest]
		if !ok {
			detail, err = mishop.ReadDetail(mishop.DefaultDir, digest)
			if err != nil {
				detail = mishop.Detail{}
			}
			cache[digest] = detail
		}
		if target != "" {
			model = selected
		}
		item := suggestion{Conflict: idx.Conflict(name, model, channels), Leads: names.Models(name)}
		if item.Conflict != "" {
			item.Reasons = append(item.Reasons, item.Conflict)
		}
		var pages []mishop.PageText
		if detail.Goods[id] {
			pages = detail.Pages
			item.Shared = len(detail.Goods) > 1
		} else {
			item.Warning = "详情校验失败，未使用 OCR"
		}
		if item.Warning != "" {
			item.Reasons = append(item.Reasons, item.Warning)
		}
		item.Hints = idx.Suggestions(sku, pages)
		if strings.TrimSpace(sku) != "" && item.Conflict == "" && len(item.Hints) == 2 && !item.Shared {
			h := item.Hints[1]
			agrees := strings.EqualFold(h.Code, sku)
			for _, e := range h.Matches {
				for _, code := range e.SKUs {
					agrees = agrees || strings.EqualFold(code, sku)
				}
			}
			if !agrees {
				item.Warning = "OCR 与已填型号不同，请核对原图"
				item.Reasons = append(item.Reasons, item.Warning+"（已填："+sku+"；原图："+h.Code+"）")
			}
		}
		out[batch] = item
	}
	if err = rows.Err(); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}
