package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Model changes do not touch the reviewed shop payload, so enqueue them explicitly.
func queueModel(ctx context.Context, tx pgx.Tx, batches []string) error {
	if len(batches) == 0 {
		return nil
	}
	var enabled bool
	if err := tx.QueryRow(ctx, "select to_regclass('catalog.rag_outbox') is not null").Scan(&enabled); err != nil || !enabled {
		return err
	}
	_, err := tx.Exec(ctx, `insert into catalog.rag_outbox as q(batch_id) select unnest($1::text[]) order by 1
 on conflict(batch_id) do update set revision=q.revision+1,queued_at=now(),processed_at=null,attempts=0,retry_at=now(),last_status=null,duration_ms=null`, batches)
	return err
}

func recordModel(ctx context.Context, tx pgx.Tx, shop, old, next string) error {
	raw, _ := json.Marshal(map[string]string{"old": old, "next": next})
	_, err := tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash)
 select batch_id,'model-history/'||gen_random_uuid()::text,'model_history',$2,source_url,clock_timestamp(),$3
 from catalog.collection_items where batch_id=$1 and item_kind='shop_product'`, shop, raw, hash(raw))
	if err != nil {
		return err
	}
	return queueModel(ctx, tx, []string{shop})
}

// Compare the displayed association before replacing it, including a legacy
// reviewed binding. Failure to save the new model rolls the removal back.
func SetModel(ctx context.Context, db modelDB, id int64, old, batch, next string) error {
	if id <= 0 || len(next) > 180 || strings.TrimSpace(next) == "" || next == old {
		return ErrDecision
	}
	shop := "mi-shop-" + strconv.FormatInt(id, 10)
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var exists bool
		err := tx.QueryRow(ctx, `select true from catalog.collection_items where batch_id=$1 and item_kind='shop_product' and review_status in ('approved','pending') for update`, shop).Scan(&exists)
		if err == pgx.ErrNoRows {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		var source string
		err = tx.QueryRow(ctx, `select source_url from catalog.collection_items where item_kind='device' and review_status in ('pending','approved') and payload->>'model'=$1 order by batch_id limit 1`, next).Scan(&source)
		if err == pgx.ErrNoRows {
			return ErrDecision
		}
		if err != nil {
			return err
		}
		if old != "" {
			if err = removeModel(ctx, tx, id, old, batch); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(map[string]any{"model": next, "reason": "手动选择技术型号", "manual": true})
		tag, err := tx.Exec(ctx, `insert into catalog.collection_items as a(batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash)
   select $1,'auto-model','auto_model',$2,$3,now(),$4 where not exists(select 1 from catalog.collection_items where batch_id=$1 and item_kind='shop_link' and review_status='approved')
   on conflict(batch_id,item_key) do update set payload=excluded.payload,source_url=excluded.source_url,captured_at=excluded.captured_at,content_hash=excluded.content_hash,review_status='pending',reviewed_at=null,review_note=null
   where a.item_kind='auto_model' and a.review_status='revoked'`, shop, raw, source, hash(raw))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		return recordModel(ctx, tx, shop, old, next)
	})
}
