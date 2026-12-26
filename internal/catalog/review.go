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
}
type Decision struct {
	Items        []Ref
	Status, Note string
	Binding      Binding
}

var ErrConflict = errors.New("记录已变更、重复或不存在，请刷新后重试")
var ErrDecision = errors.New("请检查审核条目、意见和国行商品依据")

func (b Binding) valid() bool {
	u, err := url.Parse(b.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(b.URL) > 1500 || !b.Confirmed {
		return false
	}
	for _, v := range []string{b.Brand, b.Name, b.SKU} {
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
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, ref := range d.Items {
			var kind string
			err := tx.QueryRow(ctx, `update catalog.collection_items set review_status=$3,reviewed_at=now(),review_note=$4
    where batch_id=$1 and item_key=$2 and review_status='pending' and item_kind in ('device','capability') returning item_kind`, ref.Batch, ref.Key, d.Status, d.Note).Scan(&kind)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
			if kind == "device" && d.Status == "approved" {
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
