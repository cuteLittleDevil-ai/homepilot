package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use the released catalog already imported locally. A reviewed or rejected
// declaration is never replaced by another download of the same specification.
const missingSpecs = `with linked as (
 select distinct a.payload->>'model' as model from catalog.collection_items a
 join catalog.collection_items p on p.batch_id=a.batch_id and p.item_kind='shop_product'
 where a.item_kind='auto_model' and a.review_status='pending' and p.review_status in ('pending','approved')
 and not exists(select 1 from catalog.collection_items l where l.batch_id=a.batch_id and l.item_kind='shop_link' and l.review_status='approved')
), candidates as (
 select d.*, exists(select 1 from catalog.collection_items c where c.batch_id=d.batch_id and c.item_kind='capability') as detailed
 from catalog.collection_items d join linked l on l.model=d.payload->>'model'
 where d.item_kind='device' and d.payload->>'status'='released'
)
select distinct on (payload->>'model') payload,captured_at from candidates d
where review_status='pending' and not exists (
 select 1 from candidates other where other.payload->>'model'=d.payload->>'model' and other.detailed)
order by payload->>'model',(payload->>'version')::int desc,(payload->>'ts')::bigint desc,item_key`

func fetchSpec(ctx context.Context, client *http.Client, d miot.Device, captured time.Time) ([]Item, error) {
	if !miot.ValidType(d.Type, "device") || d.Status != "released" || d.Model == "" {
		return nil, errors.New("invalid catalog entry")
	}
	url := origin + "instance?type=" + d.Type
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("spec unavailable")
	}
	const limit = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("invalid spec response")
	}
	edges, err := miot.ParseSpec(raw, d.Type)
	if err != nil {
		return nil, err
	}
	if len(edges) == 0 {
		return nil, errors.New("invalid spec declarations")
	}
	spec := miot.Details{Model: d.Model, Type: d.Type, Source: miot.Source{URL: url, Captured: time.Now().UTC(), Hash: hash(raw)}, Edges: edges}
	return specItems(d, miot.Source{URL: origin + "instances?status=all", Captured: captured}, spec), nil
}

func BackfillSpecs(ctx context.Context, db *pgxpool.Pool) error {
	rows, err := db.Query(ctx, missingSpecs)
	if err != nil {
		return err
	}
	defer rows.Close()
	type entry struct {
		device   miot.Device
		captured time.Time
	}
	var pending []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.device, &e.captured); err != nil {
			return err
		}
		pending = append(pending, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var items []Item
	for i, e := range pending {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		data, err := fetchSpec(ctx, client, e.device, e.captured)
		if err != nil {
			slog.Warn("MIoT 规格补采失败，稍后重试", "model", e.device.Model, "error", err)
			continue
		}
		items = append(items, data...)
	}
	if len(items) == 0 {
		return nil
	}
	n, err := Import(ctx, db, items)
	if err == nil {
		slog.Info("MIoT 关联规格补采完成", "rows", n)
	}
	return err
}
