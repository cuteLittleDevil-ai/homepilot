package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ShopReview struct {
	GoodsID      int64
	Digest, Note string
	Binding      Binding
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
func AdmitShop(ctx context.Context, db *pgxpool.Pool, r ShopReview, item mishop.Item) error {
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
 on conflict (batch_id,item_key) do nothing`, "mi-shop-"+strconv.FormatInt(item.GoodsID, 10), data, item.URL, item.Captured, r.Note, hash(data))
	if err == nil && tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return err
}
