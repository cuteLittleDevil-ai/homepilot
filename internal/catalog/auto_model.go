package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/community"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A model association identifies a product, never a particular firmware or
// approved capability. Keep the original shop and MIoT review rows intact.
type AutoModel struct {
	Model  string `json:"model"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func PickModel(names community.Names, idx *community.Index, item mishop.Item, sku string, local map[string]bool) (AutoModel, bool) {
	ids := names.Models(item.Name)
	reason := "中文品名与规格唯一匹配"
	if strings.TrimSpace(sku) != "" {
		matches := map[string]bool{}
		for _, e := range idx.BySKU(sku) {
			for _, m := range e.Models {
				matches[m] = true
			}
		}
		if len(matches) > 0 {
			var filtered []string
			for _, m := range ids {
				if matches[m] {
					filtered = append(filtered, m)
				}
			}
			ids = filtered
			reason = "中文品名与零售型号一致"
		}
	}
	if len(ids) != 1 || !local[ids[0]+"/"+item.Category] || idx.Conflict(item.Name, ids[0], 0) != "" {
		return AutoModel{}, false
	}
	return AutoModel{ids[0], names[ids[0]].Name, reason}, true
}

type modelDB interface {
	reader
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Begin(context.Context) (pgx.Tx, error)
}

// Replaying a collection only fills gaps. Explicit removals are durable even
// when the same goods ID appears in later snapshots.
func SyncModels(ctx context.Context, db modelDB, items []mishop.Item) (int64, error) {
	names, err := community.LoadNames(community.NamesPath)
	if err != nil || len(names) == 0 {
		return 0, err
	}
	idx, err := community.LoadGateway3(community.DefaultGateway3Path)
	if err != nil {
		return 0, err
	}
	var keys []string
	if err = db.QueryRow(ctx, `select array_agg(distinct (payload->>'model')||'/'||split_part(item_key,':',4))
 from catalog.collection_items where item_kind='device' and review_status in ('approved','pending')`).Scan(&keys); err != nil {
		return 0, err
	}
	local := map[string]bool{}
	for _, key := range keys {
		local[key] = true
	}
	products := map[int64]mishop.Item{}
	for _, p := range items {
		if p.GoodsID > 0 {
			products[p.GoodsID] = p
		}
	}
	skus := map[int64]string{}
	rows, err := db.Query(ctx, `select payload->'Quote',coalesce(payload->>'SKU','') from catalog.collection_items
 where item_kind='shop_product' and review_status in ('approved','pending')`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var p mishop.Item
		var sku string
		if err = rows.Scan(&p, &sku); err != nil {
			return 0, err
		}
		products[p.GoodsID] = p
		skus[p.GoodsID] = sku
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	var add []Item
	for id, p := range products {
		if id <= 0 {
			continue
		}
		m, ok := PickModel(names, idx, p, skus[id], local)
		if !ok {
			continue
		}
		data, _ := json.Marshal(m)
		add = append(add, Item{Batch: "mi-shop-" + strconv.FormatInt(id, 10), Key: "auto-model", Kind: "auto_model", Payload: data, URL: "https://home.miot-spec.com/p/" + m.Model, Captured: time.Now().UTC(), Hash: hash(data)})
	}
	if len(add) == 0 {
		return 0, nil
	}
	raw, err := json.Marshal(add)
	if err != nil {
		return 0, err
	}
	var added []string
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `insert into catalog.collection_items
 (batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash)
 select "Batch","Key","Kind","Payload","URL","Captured","Hash"
 from jsonb_to_recordset($1::jsonb) as r("Batch" text,"Key" text,"Kind" text,"Payload" jsonb,"URL" text,"Captured" timestamptz,"Hash" text)
 where not exists(select 1 from catalog.collection_items l where l.batch_id=r."Batch" and l.item_kind='shop_link')
 on conflict do nothing returning batch_id`, raw)
		if err != nil {
			return err
		}
		added, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		return queueModel(ctx, tx, added)
	})
	return int64(len(added)), err
}

func Unlink(ctx context.Context, db modelDB, goods int64, model, batch string) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := removeModel(ctx, tx, goods, model, batch); err != nil {
			return err
		}
		return recordModel(ctx, tx, "mi-shop-"+strconv.FormatInt(goods, 10), model, "")
	})
}

func removeModel(ctx context.Context, db modelDB, goods int64, model, batch string) error {
	if goods <= 0 || model == "" || len(model) > 180 || len(batch) > 180 {
		return ErrDecision
	}
	shop := "mi-shop-" + strconv.FormatInt(goods, 10)
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if batch == "" {
			tag, err := tx.Exec(ctx, `update catalog.collection_items a set review_status='revoked',reviewed_at=now(),review_note='用户解除自动关联'
   where batch_id=$1 and item_kind='auto_model' and review_status='pending' and payload->>'model'=$2
   and not exists(select 1 from catalog.collection_items l where l.batch_id=a.batch_id and l.item_kind='shop_link' and l.review_status='approved')`, shop, model)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrConflict
			}
			return nil
		}
		// Retain the original payload and historical release evidence.
		tag, err := tx.Exec(ctx, `update catalog.collection_items set review_status='revoked',reviewed_at=now()
   where batch_id=$1 and item_kind='shop_link' and review_status='approved' and payload->>'Batch'=$2
   and exists(select 1 from catalog.collection_items where batch_id=$2 and item_kind='device' and payload->>'model'=$3 and review_status='approved')`, shop, batch, model)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		tag, err = tx.Exec(ctx, `update catalog.collection_items set review_status='revoked',reviewed_at=now()
   where batch_id=$1 and item_kind='binding' and review_status='approved'`, batch)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		_, err = tx.Exec(ctx, `update catalog.collection_items set review_status='revoked',reviewed_at=now()
   where batch_id=$1 and item_kind='auto_model' and review_status='pending'`, shop)
		return err
	})
}
