package main

import (
	"encoding/json"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/community"
	"github.com/gin-gonic/gin"
)

func (s server) communityIndex(c *gin.Context) {
	idx, err := community.LoadGateway3(community.DefaultGateway3Path)
	if err != nil {
		fail(c, err)
		return
	}
	byModel := map[string][]community.Entry{}
	for _, e := range idx.Entries {
		for _, m := range e.Models {
			k := strings.ToLower(m)
			byModel[k] = append(byModel[k], e)
		}
	}
	c.JSON(200, gin.H{
		"loaded":  len(idx.Entries),
		"byModel": byModel,
	})
}

func (s server) communityMatch(c *gin.Context) {
	model := strings.TrimSpace(c.Query("model"))
	sku := strings.TrimSpace(c.Query("sku"))
	if (model == "" && sku == "") || len(model) > 180 || len(sku) > 180 {
		bad(c, "请提供 model 或 sku 查询参数")
		return
	}
	idx, err := community.LoadGateway3(community.DefaultGateway3Path)
	if err != nil {
		fail(c, err)
		return
	}
	var matches []community.Entry
	if model != "" {
		matches = idx.ByModel(model)
	} else {
		matches = idx.BySKU(sku)
	}
	if matches == nil {
		matches = []community.Entry{}
	}
	localMiot := json.RawMessage("[]")
	if sku != "" && len(matches) > 0 && s.db != nil {
		seen := map[string]bool{}
		var models []string
		for _, m := range matches {
			for _, id := range m.Models {
				k := strings.ToLower(id)
				if !seen[k] {
					seen[k] = true
					models = append(models, k)
				}
			}
		}
		if len(models) > 0 {
			var raw json.RawMessage
			err := s.db.QueryRow(c.Request.Context(), `select coalesce(json_agg(t order by capabilities desc,version desc,batch),'[]') from (
 select d.batch_id batch,d.item_key key,d.review_status status,d.payload->>'model' model,d.payload->'version' version,
 (select count(*) from catalog.collection_items c where c.batch_id=d.batch_id and c.item_kind='capability') capabilities
 from catalog.collection_items d
 where d.item_kind='device' and lower(d.payload->>'model')=any($1)
)t`, models).Scan(&raw)
			if err != nil {
				fail(c, err)
				return
			}
			localMiot = raw
		}
	}
	c.JSON(200, gin.H{
		"loaded":    len(idx.Entries),
		"matches":   matches,
		"localMiot": localMiot,
	})
}
