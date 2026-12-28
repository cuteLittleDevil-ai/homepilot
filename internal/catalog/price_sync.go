package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5"
)

type PriceQuote struct {
	GoodsID        int64  `json:"GoodsID"`
	PriceFen       *int64 `json:"PriceFen,omitempty"`
	MarketPriceFen *int64 `json:"MarketPriceFen,omitempty"`
	PrevPriceFen   *int64 `json:"PrevPriceFen,omitempty"`
	PriceURL       string `json:"PriceURL"`
	OnSale         *bool  `json:"OnSale,omitempty"`
	Stock          *bool  `json:"Stock,omitempty"`
	Digest         string `json:"Digest"`
}

type NewShopItem struct {
	GoodsID  int64  `json:"goodsId"`
	Name     string `json:"name"`
	Category string `json:"category"`
	PriceFen *int64 `json:"priceFen"`
	URL      string `json:"url"`
}

type ChangedPriceItem struct {
	GoodsID      int64  `json:"goodsId"`
	Name         string `json:"name"`
	PrevPriceFen *int64 `json:"prevPriceFen"`
	PriceFen     *int64 `json:"priceFen"`
	Anomaly      bool   `json:"anomaly"`
	Status       string `json:"status"`
	Note         string `json:"note"`
	URL          string `json:"url"`
}

type PriceSyncReport struct {
	Total          int                `json:"total"`
	NewProducts    int                `json:"newProducts"`
	Unchanged      int                `json:"unchanged"`
	PriceUpdated   int                `json:"priceUpdated"`
	PendingAnomaly int                `json:"pendingAnomaly"`
	NewItems       []NewShopItem      `json:"newItems"`
	ChangedItems   []ChangedPriceItem `json:"changedItems"`
}

// IsPriceAnomaly flags sharp drops (>50%), sharp spikes (>100%), or sudden missing prices.
func IsPriceAnomaly(prev, next *int64) (bool, string) {
	if prev != nil && next == nil {
		return true, fmt.Sprintf("价格异常：原价 ¥%.2f 变为暂无报价，请人工核实", float64(*prev)/100)
	}
	if prev == nil || next == nil || *prev <= 0 {
		return false, ""
	}
	if *next*2 < *prev {
		return true, fmt.Sprintf("价格异常：由 ¥%.2f 骤降至 ¥%.2f（跌幅超 50%%），请人工核实", float64(*prev)/100, float64(*next)/100)
	}
	if *next > *prev*2 {
		return true, fmt.Sprintf("价格异常：由 ¥%.2f 骤涨至 ¥%.2f（涨幅超 100%%），请人工核实", float64(*prev)/100, float64(*next)/100)
	}
	return false, ""
}

func sameInt64Ptr(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	return a != nil && b != nil && *a == *b
}

func SyncShopPrices(ctx context.Context, db modelDB, items []mishop.Item) (PriceSyncReport, error) {
	return SyncCollection(ctx, db, mishop.DefaultDir, items)
}

func SyncCollection(ctx context.Context, db modelDB, dir string, items []mishop.Item) (PriceSyncReport, error) {
	var result PriceSyncReport
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(72199032)"); err != nil {
			return err
		}
		var err error
		result, err = syncCollection(ctx, tx, dir, items)
		return err
	})
	return result, err
}

func syncCollection(ctx context.Context, db modelDB, dir string, items []mishop.Item) (PriceSyncReport, error) {
	var report PriceSyncReport
	report.Total = len(items)
	report.NewItems = []NewShopItem{}
	report.ChangedItems = []ChangedPriceItem{}
	if len(items) == 0 {
		return report, nil
	}

	type tracked struct {
		batch     string
		lastPrice *int64
		latest    *int64
		observed  time.Time
	}
	existing := map[int64]tracked{}
	rows, err := db.Query(ctx, `select p.batch_id, (p.payload->'Quote'->>'goodsId')::bigint,
 coalesce(
  (select (q.payload->>'PriceFen')::bigint from catalog.collection_items q
   where q.batch_id=p.batch_id and q.item_kind='price_quote' and q.review_status='approved'
   order by q.captured_at desc, q.item_key desc limit 1),
  (p.payload->>'PriceFen')::bigint
 )
,case when lastq.captured_at is null then (p.payload->>'PriceFen')::bigint else (lastq.payload->>'PriceFen')::bigint end,
 coalesce(lastq.captured_at,p.captured_at)
 from catalog.collection_items p left join lateral (
 select captured_at,payload from catalog.collection_items q where q.batch_id=p.batch_id and q.item_kind='price_quote' and q.review_status in ('pending','approved')
 order by captured_at desc,item_key desc limit 1) lastq on true
 where p.item_kind='shop_product' and p.review_status in ('approved','pending')`)
	if err != nil {
		return report, err
	}
	for rows.Next() {
		var batch string
		var goodsID int64
		var lastPrice, latest *int64
		var observed time.Time
		if err := rows.Scan(&batch, &goodsID, &lastPrice, &latest, &observed); err != nil {
			rows.Close()
			return report, err
		}
		existing[goodsID] = tracked{batch: batch, lastPrice: lastPrice, latest: latest, observed: observed}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return report, err
	}
	rows.Close()

	for _, item := range items {
		if item.GoodsID <= 0 || item.Digest == "" || item.Captured.IsZero() || !validSource(item.URL) {
			continue
		}
		cur, ok := existing[item.GoodsID]
		if !ok {
			added, e := collectProduct(ctx, db, dir, item)
			if e != nil {
				return report, e
			}
			if !added {
				report.Unchanged++
				continue
			}
			report.NewProducts++
			report.NewItems = append(report.NewItems, NewShopItem{
				GoodsID:  item.GoodsID,
				Name:     item.Name,
				Category: item.Category,
				PriceFen: item.Price,
				URL:      item.URL,
			})
			continue
		}
		if !item.Captured.After(cur.observed) || sameInt64Ptr(cur.latest, item.Price) {
			report.Unchanged++
			continue
		}
		anomaly, reason := IsPriceAnomaly(cur.lastPrice, item.Price)
		status := "approved"
		note := "每日报价同步：价格变化已自动记录"
		if anomaly {
			status = "pending"
			note = reason
		}
		quote := PriceQuote{
			GoodsID:        item.GoodsID,
			PriceFen:       item.Price,
			MarketPriceFen: item.MarketPrice,
			PrevPriceFen:   cur.lastPrice,
			PriceURL:       item.URL,
			OnSale:         item.OnSale,
			Stock:          item.Stock,
			Digest:         item.Digest,
		}
		data, err := json.Marshal(quote)
		if err != nil {
			return report, err
		}
		shortDigest := item.Digest
		if len(shortDigest) > 12 {
			shortDigest = shortDigest[:12]
		}
		key := "price/" + item.Captured.UTC().Format("20060102T150405Z") + "/" + shortDigest
		tag, err := db.Exec(ctx, `insert into catalog.collection_items
 (batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,reviewed_at,review_note,content_hash)
 values($1,$2,'price_quote',$3,$4,$5,$6,case when $6='approved' then now() else null end,$7,$8)
 on conflict (batch_id,item_key) do nothing`,
			cur.batch, key, data, item.URL, item.Captured, status, note, hash(data))
		if err != nil {
			return report, fmt.Errorf("sync goods %s: %w", strconv.FormatInt(item.GoodsID, 10), err)
		}
		if tag.RowsAffected() == 0 {
			report.Unchanged++
			continue
		}
		// Update in-memory lastPrice so duplicate items in one snapshot don't double-insert.
		cur.latest = item.Price
		cur.observed = item.Captured
		if !anomaly {
			cur.lastPrice = item.Price
		}
		existing[item.GoodsID] = cur
		report.ChangedItems = append(report.ChangedItems, ChangedPriceItem{
			GoodsID:      item.GoodsID,
			Name:         item.Name,
			PrevPriceFen: cur.lastPrice,
			PriceFen:     item.Price,
			Anomaly:      anomaly,
			Status:       status,
			Note:         note,
			URL:          item.URL,
		})
		if anomaly {
			report.PendingAnomaly++
		} else {
			report.PriceUpdated++
		}
	}
	_, err = SyncModels(ctx, db, items)
	return report, err
}

type PricePoint struct {
	PriceFen   *int64    `json:"priceFen"`
	PrevFen    *int64    `json:"prevFen,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
	Status     string    `json:"status"`
	Kind       string    `json:"kind"`
	Note       string    `json:"note,omitempty"`
	URL        string    `json:"url"`
}
