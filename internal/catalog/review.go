package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Ref struct{ Batch, Key string }
type Binding struct {
	Brand, Name, SKU, URL string
	Confirmed             bool
	PriceFen              *int64   `json:",omitempty"`
	PriceURL              string   `json:",omitempty"`
	Protocols             []string `json:",omitempty"`
	ProtocolURL           string   `json:",omitempty"`
}
type Decision struct {
	ShopBatch    string
	Items        []Ref
	Status, Note string
	Binding      Binding
}

var ErrConflict = errors.New("记录已变更、重复或不存在，请刷新后重试")
var ErrDecision = errors.New("请检查商品信息、审核意见及价格和协议的来源链接")

func validSource(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(raw) <= 1500 && !strings.ContainsAny(raw, " \t\r\n")
}

func (b Binding) valid() bool { return b.validFields(true) }
func (b Binding) validFields(requireSKU bool) bool {
	if !b.Confirmed || !validSource(b.URL) {
		return false
	}
	if (b.PriceFen != nil) != (b.PriceURL != "") || (b.PriceFen != nil && (*b.PriceFen < 0 || *b.PriceFen > 9007199254740991 || !validSource(b.PriceURL))) {
		return false
	}
	if (len(b.Protocols) > 0) != (b.ProtocolURL != "") || len(b.Protocols) > 20 || (b.ProtocolURL != "" && !validSource(b.ProtocolURL)) {
		return false
	}
	seen := map[string]bool{}
	for _, v := range b.Protocols {
		key := strings.ToLower(v)
		if seen[key] || v == "" || len(v) > 120 || v != strings.TrimSpace(v) || strings.ContainsAny(v, "\r\n\t") {
			return false
		}
		seen[key] = true
	}
	fields := []string{b.Brand, b.Name}
	if requireSKU || b.SKU != "" {
		fields = append(fields, b.SKU)
	}
	for _, v := range fields {
		if v == "" || v != strings.TrimSpace(v) || len(v) > 180 || strings.ContainsAny(v, "\r\n\t") {
			return false
		}
	}
	return true
}

func Review(ctx context.Context, db *pgxpool.Pool, d Decision) error {
	if len(d.Items) < 1 || len(d.Items) > 150 || len(d.Note) > 1500 || strings.TrimSpace(d.Note) == "" || (d.Status != "approved" && d.Status != "rejected") {
		return ErrDecision
	}
	if d.ShopBatch != "" && (d.Status != "approved" || len(d.Items) != 1 || !d.Binding.valid()) {
		return ErrDecision
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if d.ShopBatch != "" {
			// Serialize explicit re-linking after a removal. Retain revoked links.
			if _, err := tx.Exec(ctx, `select 1 from catalog.collection_items where batch_id=$1 and item_kind='shop_product' for update`, d.ShopBatch); err != nil {
				return err
			}
			link, _ := json.Marshal(d.Items[0])
			tag, err := tx.Exec(ctx, `insert into catalog.collection_items
 (batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,reviewed_at,review_note,content_hash)
 select batch_id,'link/'||$6,'shop_link',$2,$3,now(),'approved',now(),$4,$5 from catalog.collection_items
 where batch_id=$1 and item_kind='shop_product' and review_status='approved'
 and not exists(select 1 from catalog.collection_items where batch_id=$1 and item_kind='shop_link' and review_status='approved')
 and exists(select 1 from catalog.collection_items where batch_id=$6 and item_kind='capability')
 on conflict do nothing`, d.ShopBatch, link, d.Binding.URL, d.Note, hash(link), d.Items[0].Batch)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrConflict
			}
		}
		for _, ref := range d.Items {
			tag, err := tx.Exec(ctx, `update catalog.collection_items set review_status=$3,reviewed_at=now(),review_note=$4
    where batch_id=$1 and item_key=$2 and review_status='pending' and item_kind='device'`, ref.Batch, ref.Key, d.Status, d.Note)
			if err == nil && tag.RowsAffected() != 1 {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			if d.Status == "approved" {
				if len(d.Items) != 1 || !d.Binding.valid() {
					return ErrDecision
				}
				// Keep the human assertion separate from the unmodified MIoT payload.
				data, _ := json.Marshal(d.Binding)
				_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,reviewed_at,review_note,content_hash)
     values($1,$2,'binding',$3,$4,now(),'approved',now(),$5,$6)`, ref.Batch, "cn/"+ref.Key, data, d.Binding.URL, d.Note, hash(data))
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
}
