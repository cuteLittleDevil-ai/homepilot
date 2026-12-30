package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5"
)

type ragProduct struct {
	Published   bool              `json:"published,omitempty"`
	Association json.RawMessage   `json:"association,omitempty"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	SKU         string            `json:"sku"`
	Model       string            `json:"model"`
	URL         string            `json:"url"`
	Members     json.RawMessage   `json:"members"`
	ShopDigest  string            `json:"shopDigest,omitempty"`
	GoodsID     int64             `json:"goodsId,omitempty"`
	Family      string            `json:"family,omitempty"`
	Details     []mishop.PageText `json:"details,omitempty"`
}

// Resolve capabilities through the released identifier, never the latest collected spec.
// Only a shop_product cited by the release can supply OCR and detail pages.
const releasedDataset = `select coalesce(json_agg(json_build_object(
 'published',true,'id',d.variant_id,'name',d.display_name,'sku',d.retail_model,
 'model',case when d.model_id not like 'mi-shop:%' then d.model_id end,'url',e.url,
 'shopDigest',p.payload->'Quote'->>'sha256','goodsId',p.payload->'Quote'->'goodsId',
 'members',coalesce((select json_agg(json_build_object(
 'key',ce.item_key,'code',c.member_code,'service',c.service_code,'kind',c.member_kind,'url',ce.url)
 order by ce.item_key)
 from catalog.device_identifiers i join catalog.device_capabilities c using(release_id,spec_urn)
 join catalog.evidence ce on ce.release_id=c.release_id and ce.evidence_id=c.evidence_id
 where i.release_id=d.release_id and i.variant_id=d.variant_id and i.namespace='miot'),'[]')
 ) order by d.variant_id),'[]')
 from catalog.devices d join catalog.catalog_versions v using(release_id)
 join catalog.evidence e using(release_id,evidence_id)
 left join catalog.collection_items p on e.source_kind='shop_product' and p.batch_id=e.batch_id and p.item_key=e.item_key
 where d.release_id=$1 and v.graph_status='ready' and ($2::text[] is null or d.variant_id=any($2))`

type datasetReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readDataset(ctx context.Context, db datasetReader, ids []string) (json.RawMessage, json.RawMessage, error) {
	return readVersionDataset(ctx, db, ids, 0)
}

func readVersionDataset(ctx context.Context, db datasetReader, ids []string, release int64) (json.RawMessage, json.RawMessage, error) {
	var products []ragProduct
	var row pgx.Row
	if release == 0 {
		row = db.QueryRow(ctx, ragDataset, ids)
	} else {
		row = db.QueryRow(ctx, releasedDataset, release, ids)
	}
	if err := row.Scan(&products); err != nil {
		return nil, nil, err
	}
	return enrichDataset(products, mishop.DefaultDir)
}

func enrichDataset(products []ragProduct, dir string) (json.RawMessage, json.RawMessage, error) {
	cache := map[string]mishop.Detail{}
	versions := map[string]string{}
	for i := range products {
		p := &products[i]
		if p.ShopDigest != "" {
			detail, ok := cache[p.ShopDigest]
			if !ok {
				var err error
				detail, err = mishop.ReadDetail(dir, p.ShopDigest)
				if err != nil {
					return nil, nil, fmt.Errorf("read reviewed shop detail %s: %w", p.ID, err)
				}
				cache[p.ShopDigest] = detail
			}
			if p.GoodsID <= 0 || !detail.Goods[p.GoodsID] {
				return nil, nil, fmt.Errorf("shop detail does not contain approved goods %d", p.GoodsID)
			}
			p.Family = detail.Family
			p.Details = detail.Pages
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, nil, err
		}
		versions[p.ID] = mishop.Digest(raw)
	}
	data, err := json.Marshal(products)
	if err != nil {
		return nil, nil, err
	}
	hashes, err := json.Marshal(versions)
	return data, hashes, err
}
