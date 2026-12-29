package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5"
)

type ShopReview struct {
	GoodsID      int64
	Digest, Note string
	Binding      Binding
}

type ProductCorrection struct {
	GoodsID                                        int64
	Batch, Model, Previous, SKU, ProtocolURL, Note string
	Protocols                                      []string
	Unlink                                         bool
}

// Correct only an unpublished, conflicting product. Removing an incorrect
// reviewed association and restoring the shop record must succeed together.
func CorrectProduct(ctx context.Context, db modelDB, d ProductCorrection) error {
	shop := "mi-shop-" + strconv.FormatInt(d.GoodsID, 10)
	if d.GoodsID <= 0 || d.Batch == "" || strings.EqualFold(d.SKU, d.Previous) ||
		strings.TrimSpace(d.Note) == "" || len(d.Note) > 1500 || d.Unlink != (shop != d.Batch) {
		return ErrDecision
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "lock table catalog.collection_items in share row exclusive mode"); err != nil {
			return err
		}
		p, err := Plan(ctx, tx)
		if err != nil {
			return err
		}
		found := false
		for _, conflict := range p.Conflicts {
			if conflict.Kind == "sku" && conflict.Batch == d.Batch && conflict.Value == d.Previous {
				found = true
			}
		}
		if !found {
			return ErrConflict
		}
		var product struct {
			Binding
			Quote json.RawMessage
		}
		err = tx.QueryRow(ctx, `select payload from catalog.collection_items
		 where batch_id=$1 and item_kind='shop_product' and review_status='approved'
		 and not exists(select 1 from catalog.evidence where batch_id in ($1,$2))`, shop, d.Batch).Scan(&product)
		if err == pgx.ErrNoRows {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		product.SKU, product.Protocols, product.ProtocolURL = d.SKU, d.Protocols, d.ProtocolURL
		if !product.valid() {
			return ErrDecision
		}
		if d.Unlink {
			if err := Unlink(ctx, tx, d.GoodsID, d.Model, d.Batch); err != nil {
				return err
			}
		}
		data, err := json.Marshal(product)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update catalog.collection_items set payload=$2,content_hash=$3,reviewed_at=now(),review_note=$4
		 where batch_id=$1 and item_kind='shop_product'`, shop, data, hash(data), d.Previous+" → "+d.SKU+" · "+d.Note)
		if err != nil {
			return err
		}
		after, err := Plan(ctx, tx)
		if err != nil {
			return err
		}
		for _, conflict := range after.Conflicts {
			if conflict.Batch == shop || conflict.Batch == d.Batch {
				return ErrConflict
			}
		}
		return nil
	})
}

func (r ShopReview) validate(item mishop.Item) error {
	if item.GoodsID <= 0 || r.GoodsID != item.GoodsID || item.Digest == "" || r.Digest != item.Digest || item.Captured.IsZero() {
		return ErrConflict
	}
	if !r.Binding.validFields(false) || r.Binding.URL != item.URL || len(r.Note) > 1500 || strings.TrimSpace(r.Note) == "" {
		return ErrDecision
	}
	return nil
}

// Store the reviewed values alongside the original quote, independently of MIoT.
func AdmitShop(ctx context.Context, db modelDB, r ShopReview, item mishop.Item) error {
	if err := r.validate(item); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Binding
		Quote mishop.Item
	}{r.Binding, item})
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `insert into catalog.collection_items
 (batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,reviewed_at,review_note,content_hash)
 values($1,'product','shop_product',$2,$3,$4,'approved',now(),$5,$6)
 on conflict (batch_id,item_key) do update set payload=excluded.payload,content_hash=excluded.content_hash,review_status='approved',reviewed_at=now(),review_note=excluded.review_note
 where collection_items.item_kind='shop_product' and collection_items.review_status='pending'
 and collection_items.payload->'Quote'->>'sha256'=excluded.payload->'Quote'->>'sha256' `, "mi-shop-"+strconv.FormatInt(item.GoodsID, 10), data, item.URL, item.Captured, r.Note, hash(data))
	if err == nil && tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return err
}
