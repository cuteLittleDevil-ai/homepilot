package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
)

const unlinkedShop = `p.item_kind='shop_product' and p.review_status='approved'
 and not exists(select 1 from catalog.collection_items l where l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved')`

func (s server) unlinked(c *gin.Context) {
	s.query(c, `select coalesce(json_agg(json_build_object('batch',p.batch_id,'binding',p.payload-'Quote','goodsId',p.payload->'Quote'->'goodsId','category',p.payload->'Quote'->'category') order by p.reviewed_at desc),'[]')
 from catalog.collection_items p where `+unlinkedShop)
}

func readShop() (mishop.Snapshot, error) {
	var snapshot mishop.Snapshot
	raw, err := os.ReadFile(filepath.Join(mishop.DefaultDir, "snapshot.json"))
	if os.IsNotExist(err) {
		return mishop.Snapshot{Items: []mishop.Item{}}, nil
	}
	if err != nil {
		return snapshot, err
	}
	err = json.Unmarshal(raw, &snapshot)
	return snapshot, err
}

func (s server) shop(c *gin.Context) {
	snapshot, err := readShop()
	if err != nil {
		fail(c, err)
		return
	}
	var admitted []int64
	err = s.db.QueryRow(c.Request.Context(), `select coalesce(array_agg((payload->'Quote'->>'goodsId')::bigint),'{}') from catalog.collection_items where item_kind='shop_product' and review_status='approved'`).Scan(&admitted)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": snapshot.Items, "capturedAt": snapshot.Captured, "admitted": admitted})
}

func (s server) admitShop(c *gin.Context) {
	var r catalog.ShopReview
	if c.ShouldBindJSON(&r) != nil || r.GoodsID <= 0 || r.Digest == "" {
		bad(c, "请检查商城编号和采集版本")
		return
	}
	var item mishop.Item
	err := s.db.QueryRow(c.Request.Context(), `select payload->'Quote' from catalog.collection_items where item_kind='shop_product' and review_status='pending' and payload->'Quote'->>'goodsId'=$1`, strconv.FormatInt(r.GoodsID, 10)).Scan(&item)
	if err == nil {
		reviewResult(c, catalog.AdmitShop(c.Request.Context(), s.db, r, item), 1)
		return
	}
	if err != pgx.ErrNoRows {
		fail(c, err)
		return
	}
	snapshot, err := readShop()
	if err != nil {
		fail(c, err)
		return
	}
	for _, item := range snapshot.Items {
		if item.GoodsID == r.GoodsID {
			err := catalog.AdmitShop(c.Request.Context(), s.db, r, item)
			if err == nil {
				if _, e := catalog.SyncModels(c.Request.Context(), s.db, nil); e != nil {
					slog.Warn("入库后关联失败", "error", e)
				}
			}
			reviewResult(c, err, 1)
			return
		}
	}
	reviewResult(c, catalog.ErrConflict, 0)
}

func (s server) syncShopPrices(c *gin.Context) {
	snapshot, err := readShop()
	if err != nil {
		fail(c, err)
		return
	}
	report, err := catalog.SyncShopPrices(c.Request.Context(), s.db, snapshot.Items)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, report)
}

func (s server) priceHistory(c *gin.Context) {
	batch := c.Param("batch")
	s.query(c, `with target as (
 select $1::text batch_id
 union
 select l.batch_id from catalog.collection_items l
 where l.item_kind='shop_link' and l.review_status='approved' and l.payload->>'Batch'=$1
), points as (
 select (i.payload->>'PriceFen')::bigint price_fen, null::bigint prev_fen, i.captured_at observed_at,
  i.review_status status, i.item_kind kind, i.review_note note, i.source_url url
 from catalog.collection_items i join target using(batch_id)
 where i.item_kind in ('shop_product','binding') and i.review_status in ('pending','approved') and i.payload->>'PriceFen' is not null
 union all
 select (q.payload->>'PriceFen')::bigint, (q.payload->>'PrevPriceFen')::bigint, q.captured_at,
  q.review_status, q.item_kind, q.review_note, q.source_url
 from catalog.collection_items q join target using(batch_id)
 where q.item_kind='price_quote'
)
select coalesce(json_agg(json_build_object('priceFen',price_fen,'prevFen',prev_fen,'observedAt',observed_at,'status',status,'kind',kind,'note',note,'url',url) order by observed_at desc, kind desc),'[]')
from points`, batch)
}
