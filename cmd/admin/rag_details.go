package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/jackc/pgx/v5"
)

type ragProduct struct {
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

// Full builds, outbox updates and search verification must hash the same material.
func readDataset(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, ids []string) (json.RawMessage, json.RawMessage, error) {
	var products []ragProduct
	if err := db.QueryRow(ctx, ragDataset, ids).Scan(&products); err != nil {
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
